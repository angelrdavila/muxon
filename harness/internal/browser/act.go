package browser

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/chromedp/cdproto/cdp"
	jsonv2 "github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/dom"
	"github.com/chromedp/cdproto/input"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

// waitPause is how long WaitFor lets a page rest between two looks, at least.
const waitPause = 250 * time.Millisecond

// objects names what an action holds on to in a page.
const objects = "muxon"

var errMoved = errors.New("something else moved over it at the last moment, so nothing was clicked. Read the page again")

// element is something on the page that a reference names.
type element struct {
	a      *action
	line   *line
	ref    string
	doc    *document
	object runtime.RemoteObjectID
}

// outcome is what a function of page.js returns.
type outcome struct {
	X       float64 `json:"x"`
	Y       float64 `json:"y"`
	Problem string  `json:"problem"`
	By      struct {
		Tag  string `json:"tag"`
		Text string `json:"text"`
	} `json:"by"`
	// Origin is the site of the document that answered.
	Origin  string   `json:"origin"`
	Done    bool     `json:"done"`
	Empty   bool     `json:"empty"`
	Kind    string   `json:"kind"`
	Got     string   `json:"got"`
	Options []string `json:"options"`
	Count   int      `json:"count"`
}

// element finds what a reference names, to do something with it.
func (a *action) element(now *outline, ref string) (*element, error) {
	el, err := a.named(now, ref)
	if err == nil && el.line.disabled {
		return nil, el.fail("is disabled")
	}
	return el, err
}

// named finds what a reference names on the page as it is now.
func (a *action) named(now *outline, ref string) (*element, error) {
	l, was, err := now.find(ref)
	if err != nil {
		return nil, err
	}
	ref = strings.Trim(ref, "[] ")
	if was.rest {
		return nil, fmt.Errorf("%s is only a place to read on from. Use a reference of an element", ref)
	}
	el := &element{a: a, line: l, ref: ref, doc: l.doc}
	el.object, err = a.resolve(l.doc, l.key.node)
	if err != nil {
		return nil, err
	}
	return el, nil
}

func (el *element) fail(why string) error {
	what, _ := el.line.show()
	return fmt.Errorf("%s [%s] %s", what, el.ref, why)
}

func (a *action) resolve(doc *document, node cdp.BackendNodeID) (runtime.RemoteObjectID, error) {
	if doc.world == 0 {
		return "", errors.New("this part of the page can't be used, only read")
	}
	ctx, cancel := context.WithTimeoutCause(a.ctx, answerLimit, errStuck)
	defer cancel()
	found, err := call(ctx, a.e.conn, doc.session, dom.ResolveNode, dom.ResolveNodeParams{
		BackendNodeID: node, ExecutionContextID: doc.world, ObjectGroup: objects,
	})
	if err != nil || found.Object == nil {
		return "", a.failed(err)
	}
	return found.Object.ObjectID, nil
}

// letGo releases what an action held on to in a page.
func (a *action) letGo(doc *document) {
	for ; doc != nil; doc = doc.parent {
		send(a.e.conn, doc.session, runtime.ReleaseObjectGroup, runtime.ReleaseObjectGroupParams{ObjectGroup: objects})
	}
}

// failed returns why a page did not do what it was told.
func (a *action) failed(err error) error {
	switch {
	case a.ctx.Err() != nil:
		return context.Cause(a.ctx)
	case a.e.over():
		return errEnded
	case errors.Is(err, errStuck):
		return errStuck
	}
	return errors.New("the page changed at the last moment. Read it again")
}

// ask calls a function of page.js for an element.
func (a *action) ask(doc *document, object runtime.RemoteObjectID, function string, args ...any) (outcome, error) {
	names := []string{"on"}
	params := runtime.CallFunctionOnParams{ObjectID: object, ReturnByValue: yes(), AwaitPromise: yes()}
	// In a sandboxed frame a field takes the focus only when a person wants it to.
	if slices.Contains([]string{"focus", "field", "enter", "choose"}, function) {
		params.UserGesture = yes()
	}
	for i, arg := range args {
		value, err := json.Marshal(arg)
		if err != nil {
			return outcome{}, err
		}
		names = append(names, "arg"+strconv.Itoa(i))
		params.Arguments = append(params.Arguments, &runtime.CallArgument{Value: jsonv2.Value(value)})
	}
	// A text has no functions of an element, but the element around it has.
	params.FunctionDeclaration = fmt.Sprintf("function(%s) { const on = this.nodeType === 3 ? this.parentElement : this; return muxon.%s(%s); }",
		strings.Join(names[1:], ", "), function, strings.Join(names, ", "))
	ctx, cancel := context.WithTimeoutCause(a.ctx, answerLimit, errStuck)
	defer cancel()
	answer, err := call(ctx, a.e.conn, doc.session, runtime.CallFunctionOn, params)
	if err != nil || answer.ExceptionDetails != nil || answer.Result == nil {
		return outcome{}, a.failed(err)
	}
	var o outcome
	if err := unmarshal(answer.Result.Value, &o); err != nil {
		return outcome{}, a.failed(err)
	}
	return o, nil
}

func (el *element) ask(function string, args ...any) (outcome, error) {
	o, err := el.a.ask(el.doc, el.object, function, args...)
	if err == nil && o.Problem != "" {
		err = el.fail(o.explain())
	}
	return o, err
}

// explain says in words what page.js found in the way.
func (o outcome) explain() string {
	switch o.Problem {
	case "hidden":
		return "is not visible"
	case "outside":
		return "can't be scrolled into view"
	case "covered":
		what := plainWord(o.By.Tag)
		if o.By.Text != "" {
			what += " " + quote(o.By.Text)
		}
		return "is covered by another element: " + what
	case "disabled":
		return "is disabled"
	case "readonly":
		return "can only be read"
	case "focus":
		return "does not take keys"
	case "no field":
		return "is not a field for text"
	case "file":
		return "asks for a file. Choosing files is not possible"
	case "format":
		return "does not take this text. It is a field for a " + plainWord(o.Kind) + ", in the form " + example(o.Kind)
	case "not taken":
		return "did not take the secret"
	case "no list":
		return "is not a list of the browser. Click it, and then click the option"
	case "option disabled":
		return "has this option, but it is disabled"
	case "no option":
		return "has no such option. " + o.offer()
	}
	return "can't be used: " + plainWord(o.Problem)
}

func (o outcome) offer() string {
	quoted := make([]string, 0, len(o.Options))
	size := 0
	for _, option := range o.Options {
		if size += len(option); size > maxOptions {
			break
		}
		quoted = append(quoted, quote(option))
	}
	return fmt.Sprintf("It has %d: %s", o.Count, strings.Join(quoted, ", "))
}

// example shows how a field of a kind wants its value, as the HTML standard has it.
func example(kind string) string {
	switch kind {
	case "date":
		return "2026-01-31"
	case "time":
		return "13:45"
	case "datetime-local":
		return "2026-01-31T13:45"
	case "month":
		return "2026-01"
	case "week":
		return "2026-W05"
	case "color":
		return "#ff8800"
	}
	return "of a number within its limits"
}

// click presses the mouse where an element is.
func (el *element) click() error {
	at, err := el.ask("point")
	if err != nil {
		return err
	}
	guarded := []*document{el.doc}
	for d := el.doc; d.parent != nil; d = d.parent {
		owner, err := el.a.resolve(d.parent, d.owner)
		if err != nil {
			return err
		}
		if at, err = el.a.ask(d.parent, owner, "through", at.X, at.Y); err != nil {
			return err
		}
		if at.Problem != "" {
			return el.fail("is in a frame, and that " + at.explain())
		}
		guarded = append(guarded, d.parent)
	}
	mouse := func(kind input.DispatchMouseEventType, button input.MouseButton, buttons int64) pending[cdp.Empty] {
		return send(el.a.e.conn, el.a.page(), input.DispatchMouseEvent, input.DispatchMouseEventParams{
			Type: kind, X: at.X, Y: at.Y, Button: button, Buttons: buttons, ClickCount: min(buttons+1, 1),
		})
	}
	mouse(input.DispatchMouseEventTypeMouseMoved, input.MouseButtonNone, 0)
	mouse(input.DispatchMouseEventTypeMousePressed, input.MouseButtonLeft, 1)
	if err := el.a.done(mouse(input.DispatchMouseEventTypeMouseReleased, input.MouseButtonLeft, 0)); err != nil {
		return err
	}
	return el.a.landed(guarded)
}

// page returns the session of the current tab.
func (a *action) page() target.SessionID {
	t, _ := a.e.current()
	return t.session
}

// done waits until the page took in what a person would do. A page that does not answer
// is noticed when it is looked at again.
func (a *action) done(p pending[cdp.Empty]) error {
	ctx, cancel := context.WithTimeoutCause(a.ctx, answerLimit, errStuck)
	defer cancel()
	_, err := p.wait(ctx)
	switch {
	case err == nil:
	case a.ctx.Err() != nil || a.e.over():
		return a.failed(err)
	case errors.Is(err, errStuck):
		t, _ := a.e.current()
		a.e.change(t.id, func(t *tab) { t.stuck = true })
	}
	return nil
}

// landed reports whether a click hit what was meant. docs are the document of the element
// and the ones around it.
func (a *action) landed(docs []*document) error {
	if t, _ := a.e.current(); t.stuck {
		return nil
	}
	ctx, cancel := context.WithTimeoutCause(a.ctx, answerLimit, errStuck)
	defer cancel()
	for i, d := range docs {
		answer, err := call(ctx, a.e.conn, d.session, runtime.Evaluate, runtime.EvaluateParams{
			Expression: "muxon.landed()", ContextID: d.world, ReturnByValue: yes(),
		})
		// After a click that opened another page there is nobody to answer.
		var how string
		if err != nil || answer.Result == nil || unmarshal(answer.Result.Value, &how) != nil {
			continue
		}
		switch {
		case how == "missed":
			return errMoved
		case how == "none" && i == 0:
			a.e.note("The page may not have got the click. If nothing changed, the browser may show a window of its own over the page. Then open the page again.")
		}
	}
	return nil
}

// fill replaces the text of a field.
func (el *element) fill(words string) error {
	o, err := el.ask("field", words)
	if err != nil || o.Done || words == "" && o.Empty {
		return err
	}
	if words == "" {
		return el.a.press("Delete")
	}
	return el.a.done(send(el.a.e.conn, el.a.page(), input.InsertText, input.InsertTextParams{Text: words}))
}

func (a *action) press(key string) error {
	strokes, err := keystrokes(key)
	if err != nil {
		return err
	}
	var last pending[cdp.Empty]
	for _, stroke := range strokes {
		last = send(a.e.conn, a.page(), input.DispatchKeyEvent, *stroke)
	}
	return a.done(last)
}

// waitFor returns when a text is on the page, or false when it does not come in time.
func (a *action) waitFor(wanted string, r *refs) (bool, error) {
	start, asked := time.Now(), a.limit.asked
	for {
		began := time.Now()
		t, err := a.ready()
		if err != nil {
			return false, err
		}
		if t.ready && t.coming == "" {
			now, err := a.look(t, r)
			if err != nil {
				return false, err
			}
			if _, found := now.search(wanted, maxView); found > 0 {
				return true, nil
			}
		}
		// A large page takes a while to read, and gets as much time to do its own work.
		pause := max(waitPause, time.Since(began))
		if time.Since(start)-(a.limit.asked-asked)+pause > waitLimit {
			return false, nil
		}
		timer := time.NewTimer(pause)
		select {
		case <-timer.C:
		case <-a.e.lost:
			timer.Stop()
			return false, errEnded
		case <-a.ctx.Done():
			timer.Stop()
			return false, context.Cause(a.ctx)
		}
	}
}

// back goes to the page before, or to the tab that opened this one when there is none.
func (a *action) back() error {
	t, _ := a.e.current()
	history, err := call(a.ctx, a.e.conn, t.session, page.GetNavigationHistory, cdp.Empty{})
	if err != nil {
		return a.failed(err)
	}
	if i := int(history.CurrentIndex) - 1; i >= 0 && i < len(history.Entries) && siteOf(history.Entries[i].URL) != "" {
		_, err := call(a.ctx, a.e.conn, t.session, page.NavigateToHistoryEntry, page.NavigateToHistoryEntryParams{EntryID: history.Entries[i].ID})
		if err != nil {
			return a.failed(err)
		}
		return nil
	}
	if a.e.count() < 2 {
		return errors.New("there is no page to go back to")
	}
	a.e.note("The tab was closed, because it has no page to go back to. The one before it is the current one now.")
	return a.e.shut(a.ctx, []target.ID{t.id})
}

// visit goes to an address in the current tab. The caller has asked for its site.
func (a *action) visit(address security.Address) error {
	t, err := a.freeTab()
	if err != nil {
		return err
	}
	if err := a.e.shut(a.ctx, a.e.others(t.id)); err != nil {
		return a.failed(err)
	}
	a.e.change(t.id, func(t *tab) {
		t.granted[address.Site()] = true
		a.e.outside.renew()
	})
	arrived := make(chan arrival, 1)
	sent := send(a.e.conn, t.session, page.Navigate, page.NavigateParams{URL: address.String()})
	go func() {
		result, err := sent.wait(a.ctx)
		arrived <- arrival{result, err}
		a.e.tell()
	}()
	err = a.settle(func() string {
		if len(arrived) == 0 {
			return "the site has not answered yet"
		}
		return ""
	})
	if err != nil || len(arrived) == 0 {
		return err
	}
	return a.arrive(t, <-arrived)
}

// arrival is how a visit ended.
type arrival struct {
	page.NavigateResult
	err error
}

func (a *action) arrive(t sight, how arrival) error {
	switch {
	case a.refused != nil:
		return a.refused
	case how.err != nil:
		return a.failed(how.err)
	case how.IsDownload:
	case how.ErrorText != "":
		// The error of this call says it, so the next call does not have to.
		a.e.change(t.id, func(t *tab) { a.e.problems.drop(failedRequest(http.MethodGet, t.lost, how.ErrorText)) })
		return fmt.Errorf("the page could not be opened: %s. %s", plainWord(how.ErrorText), noServer)
	case how.LoaderID != "":
		a.e.change(t.id, func(*tab) { a.e.outside.settled() })
	}
	return nil
}

// freeTab returns the current tab, or a new one when nothing can be opened in that. A
// page that a script keeps busy does not go away.
func (a *action) freeTab() (sight, error) {
	t, open := a.e.current()
	if open && t.ready && !t.crashed && !t.stuck && t.coming == "" {
		_, err := a.changed(t)
		if !errors.Is(err, errStuck) {
			return t, err
		}
	}
	if err := a.e.add(a.ctx); err != nil {
		return t, a.failedToStart(err)
	}
	t, _ = a.e.current()
	return t, nil
}

func (a *action) failedToStart(err error) error {
	if a.ctx.Err() != nil {
		return context.Cause(a.ctx)
	}
	return fmt.Errorf("open a tab in the browser: %w", err)
}
