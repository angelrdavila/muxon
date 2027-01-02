// Package browser finds, starts and drives a Chromium browser that is installed. It shows
// a page as an outline in which everything that can be used has a reference.
//
// The browser has a profile of its own that is deleted with it. It asks before the page
// goes to another site, and what it returns is content from the web.
package browser

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

const (
	// maxView bounds what a View says in all, and maxReport its notices and problems.
	maxView   = 16 << 10
	maxReport = 4 << 10
	// waitLimit is how long WaitFor waits. It leaves time to read the page afterwards.
	waitLimit = 20 * time.Second
	// noServer is the advice for a page that could not be loaded.
	noServer = "Check its server: it may have stopped, be still starting or have a new address. Then open the page again."
)

var (
	// ErrClosed is returned after [Browser.Close].
	ErrClosed = errors.New("the browser can't be used any more")
	// ErrNotOpen is returned when there is no page yet.
	ErrNotOpen = errors.New("no page is open. Open one first")
)

// Options say which browser to start and how.
type Options struct {
	// Path is the program. Empty means the first common browser that is found.
	Path string
	// Visible shows the window of the browser.
	Visible bool
	// Args are extra flags for the browser.
	Args []string
	// Offline keeps every page away from other computers.
	Offline bool
	// Temp is the folder for the profile of the browser. Empty means the one of the system.
	Temp string
	// ScrubKeys are names of environment variables that the browser must not get, besides
	// the usual ones.
	ScrubKeys []string
}

// Approve returns nil when the page may go to an address. Nothing was sent to its site
// before, and the page is not opened when Approve returns an error. It must return when
// ctx ends.
type Approve func(ctx context.Context, address security.Address) error

// View is what a page looks like after a call.
type View struct {
	// Title and URL are of the current page. A call that fails returns the URL too.
	Title, URL string
	// Target is what a reference named, such as `button "Send"`, when the call did
	// something with it.
	Target string
	// Outline is the page, or the part of it that was asked for. All text of the page in
	// it is quoted.
	Outline string
	// Picture is what [Browser.Screenshot] or [Browser.Inspect] took.
	Picture *Picture
	// Layout is what [Browser.Inspect] found wrong with where things are, a line for each.
	Layout []string
	// Unfinished says why the page may still change. It is empty when the page is quiet.
	Unfinished string
	// Missing is set when [Browser.WaitFor] gave up, because the text did not come.
	Missing bool
	// Notices are what happened since the last call, such as dialogs and new tabs.
	Notices []string
	// Problems are the errors of the page since the last call.
	Problems []string
	// Refused is what [Approve] returned when the page wanted to go to a site and was not
	// allowed to.
	Refused error
	// Outside are the sites on other computers that something in the browser came from. It
	// is empty when everything came from this computer. A call that fails returns it too,
	// because its error can have text of the page in it.
	Outside []string
}

// String returns the view as the model gets it.
func (v View) String() string {
	var b strings.Builder
	b.WriteString(v.head())
	b.WriteString(v.Outline)
	if len(v.Problems) > 0 {
		b.WriteString("Errors since the last call:\n")
		for _, problem := range v.Problems {
			b.WriteString("  " + problem + "\n")
		}
	}
	return b.String()
}

func (v View) head() string {
	var b strings.Builder
	b.WriteString("Page: ")
	if v.Title != "" {
		b.WriteString(quote(v.Title) + " — ")
	}
	b.WriteString(quoteURL(v.URL) + "\n")
	for _, notice := range v.Notices {
		b.WriteString("Note: " + notice + "\n")
	}
	if v.Unfinished != "" {
		b.WriteString("Note: " + v.Unfinished + "\n")
	}
	return b.String()
}

// Browser is a browser that starts with the first [Browser.Open]. It does one call after
// the other, and each has a limit of 30 seconds without the time that [Approve] takes. It
// is safe for concurrent use.
type Browser struct {
	refs *refs
	// turn holds a value while a call runs.
	turn   chan struct{}
	closed chan struct{}
	close  sync.Once

	mu     sync.Mutex
	opt    Options
	engine *engine
}

// New returns a browser that is not started yet.
func New(opt Options) *Browser {
	return &Browser{opt: opt, refs: newRefs(), turn: make(chan struct{}, 1), closed: make(chan struct{})}
}

// Configure changes how the browser starts the next time. One that runs stays as it is.
func (b *Browser) Configure(opt Options) {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.opt = opt
}

// Running reports whether the browser has started and not ended since.
func (b *Browser) Running() bool {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.engine != nil && !b.engine.over()
}

// Outside returns the sites on other computers that something in the browser came from,
// like [View.Outside], before a call uses the page.
func (b *Browser) Outside(ctx context.Context) []string {
	b.mu.Lock()
	e := b.engine
	b.mu.Unlock()
	if e == nil {
		return nil
	}
	return e.elsewhere(ctx)
}

// Open goes to an address, and starts the browser when it does not run. Tabs that the
// page before opened are closed.
func (b *Browser) Open(ctx context.Context, approve Approve, address security.Address) (View, error) {
	return b.do(ctx, approve, func(a *action) (View, error) {
		note := ""
		if a.e != nil && a.e.over() {
			note = "The browser had ended: it crashed, or its window was closed. This is a new one, without the sign-ins of the old one."
			a.e = nil
		}
		if a.e == nil || !a.e.shows(address.Site()) {
			if err := a.permit(address); err != nil {
				return View{}, err
			}
		}
		if a.e == nil {
			if err := b.start(a); err != nil {
				return View{}, err
			}
		}
		if note != "" {
			a.e.note(note)
		}
		if err := a.visit(address); err != nil {
			return View{}, err
		}
		return b.view(a, nil)
	})
}

// Read returns the page, the part below a reference, or what follows it.
func (b *Browser) Read(ctx context.Context, approve Approve, ref string) (View, error) {
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		if err := a.settle(nil); err != nil {
			return View{}, err
		}
		return b.show(a, func(now *outline, limit int) (string, error) { return now.read(ref, limit) })
	})
}

// Find returns the lines of the page that contain a text, each with a reference.
func (b *Browser) Find(ctx context.Context, approve Approve, text string) (View, error) {
	if squeeze(text) == "" {
		return View{}, errors.New("give a text to find")
	}
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		if err := a.settle(nil); err != nil {
			return View{}, err
		}
		return b.show(a, func(now *outline, limit int) (string, error) {
			lines, found := now.search(text, limit)
			if found == 0 {
				return fmt.Sprintf("Nothing on the page contains %s.\n", quote(text)), nil
			}
			return lines, nil
		})
	})
}

// Click clicks what a reference names.
func (b *Browser) Click(ctx context.Context, approve Approve, ref string) (View, error) {
	return b.on(ctx, approve, ref, (*element).click)
}

// Type replaces the text of a field. Then it presses key, when it is not empty.
func (b *Browser) Type(ctx context.Context, approve Approve, ref, text, key string) (View, error) {
	return b.typeWith(ctx, approve, ref, key, func(el *element) error { return el.fill(text) })
}

// typeWith fills a field and then presses key, when it is not empty.
func (b *Browser) typeWith(ctx context.Context, approve Approve, ref, key string, fill func(*element) error) (View, error) {
	if key != "" {
		if _, err := keystrokes(key); err != nil {
			return View{}, err
		}
	}
	return b.on(ctx, approve, ref, func(el *element) error {
		if err := fill(el); err != nil || key == "" {
			return err
		}
		return el.a.press(key)
	})
}

// Select chooses the option of a list that has a text.
func (b *Browser) Select(ctx context.Context, approve Approve, ref, option string) (View, error) {
	return b.on(ctx, approve, ref, func(el *element) error {
		_, err := el.ask("choose", option)
		return err
	})
}

// Press presses a key, such as "Enter" or "Control+K". An empty ref means wherever the
// page has its focus.
func (b *Browser) Press(ctx context.Context, approve Approve, ref, key string) (View, error) {
	if _, err := keystrokes(key); err != nil {
		return View{}, err
	}
	if ref != "" {
		return b.on(ctx, approve, ref, func(el *element) error {
			if _, err := el.ask("focus"); err != nil {
				return err
			}
			return el.a.press(key)
		})
	}
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		before, err := a.look(t, b.refs)
		if err != nil {
			return View{}, err
		}
		if err := a.press(key); err != nil {
			return View{}, err
		}
		if err := a.settle(nil); err != nil {
			return View{}, err
		}
		return b.view(a, before)
	})
}

// WaitFor waits until a text is on the page. When it does not come, Missing is set and
// Unfinished says so.
func (b *Browser) WaitFor(ctx context.Context, approve Approve, text string) (View, error) {
	if squeeze(text) == "" {
		return View{}, errors.New("give a text to wait for")
	}
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		found, err := a.waitFor(text, b.refs)
		if err != nil {
			return View{}, err
		}
		if !found {
			a.unfinished = fmt.Sprintf("Waited for %s, but %s is not on the page.", waitLimit, quote(text))
		}
		view, err := b.view(a, nil)
		view.Missing = !found
		return view, err
	})
}

// Back goes back to the page before.
func (b *Browser) Back(ctx context.Context, approve Approve) (View, error) {
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		if err := a.back(); err != nil {
			return View{}, err
		}
		if err := a.settle(nil); err != nil {
			return View{}, err
		}
		return b.view(a, nil)
	})
}

// Stop ends the browser and deletes its profile. Open starts a new one.
func (b *Browser) Stop(ctx context.Context) error {
	if err := b.take(ctx); err != nil {
		return err
	}
	defer b.release()
	return b.end()
}

// Close ends the browser for good, also while a call runs, and returns when nothing of it
// is left.
func (b *Browser) Close() error {
	b.close.Do(func() { close(b.closed) })
	b.turn <- struct{}{}
	defer b.release()
	return b.end()
}

// take waits until no other call runs.
func (b *Browser) take(ctx context.Context) error {
	select {
	case b.turn <- struct{}{}:
	case <-b.closed:
		return ErrClosed
	case <-ctx.Done():
		return context.Cause(ctx)
	}
	select {
	case <-b.closed:
		b.release()
		return ErrClosed
	default:
		return nil
	}
}

func (b *Browser) release() { <-b.turn }

// end stops the browser. The caller has the turn.
func (b *Browser) end() error {
	b.mu.Lock()
	e := b.engine
	b.engine = nil
	b.mu.Unlock()
	if e == nil {
		return nil
	}
	return e.stop()
}

// do runs a call within its limit.
func (b *Browser) do(ctx context.Context, approve Approve, run func(*action) (View, error)) (View, error) {
	if err := b.take(ctx); err != nil {
		return View{}, err
	}
	defer b.release()
	ctx, limit := newLimit(ctx)
	defer limit.end()
	done := make(chan struct{})
	defer close(done)
	go func() {
		select {
		case <-b.closed:
			limit.cancel(ErrClosed)
		case <-done:
		}
	}()
	a := &action{ctx: ctx, e: b.engine, approve: approve, limit: limit}
	view, err := run(a)
	if ctx.Err() != nil && err != nil {
		err = context.Cause(ctx)
	}
	if err != nil && a.e != nil {
		t, _ := a.e.current()
		view.URL, view.Outside = t.address(), a.e.elsewhere(ctx)
	}
	if errors.Is(err, errEnded) {
		err = errors.Join(err, b.end())
	}
	return view, err
}

// start starts a browser in place of one that ended.
func (b *Browser) start(a *action) error {
	if err := b.end(); err != nil {
		return err
	}
	b.mu.Lock()
	opt := b.opt
	b.mu.Unlock()
	e, err := start(a.ctx, opt)
	if err != nil {
		return err
	}
	b.mu.Lock()
	b.engine = e
	b.mu.Unlock()
	a.e = e
	return nil
}

// use runs a call that needs a page.
func (b *Browser) use(ctx context.Context, approve Approve, run func(*action, sight) (View, error)) (View, error) {
	return b.do(ctx, approve, func(a *action) (View, error) {
		if a.e == nil {
			return View{}, ErrNotOpen
		}
		t, err := a.ready()
		if err != nil {
			return View{}, err
		}
		a.e.change(t.id, func(t *tab) { t.stuck = false })
		if t.coming != "" || !t.ready {
			if err := a.settle(nil); err != nil {
				return View{}, err
			}
			if t, err = a.ready(); err != nil {
				return View{}, err
			}
		}
		return run(a, t)
	})
}

// on runs a call that does something with an element.
func (b *Browser) on(ctx context.Context, approve Approve, ref string, act func(*element) error) (View, error) {
	return b.use(ctx, approve, func(a *action, t sight) (View, error) {
		before, err := a.look(t, b.refs)
		if err != nil {
			return View{}, err
		}
		el, err := a.element(before, ref)
		if err != nil {
			return View{}, err
		}
		err = act(el)
		a.letGo(el.doc)
		if err != nil {
			return View{}, err
		}
		if err := a.settle(nil); err != nil {
			return View{}, err
		}
		view, err := b.view(a, before)
		view.Target, _ = el.line.show()
		return view, err
	})
}

// view returns the page. When it is too long, and before is the same page as it was before
// the call, only what changed is shown.
func (b *Browser) view(a *action, before *outline) (View, error) {
	return b.show(a, func(now *outline, limit int) (string, error) {
		whole, err := now.read("", limit)
		if err != nil || before == nil || before.root.doc.loader != now.root.doc.loader || !now.cut {
			return whole, err
		}
		changed := now.changes(before, limit)
		if changed == "" {
			return "Nothing on the page changed. It is long, so it is not shown again.\n", nil
		}
		return "The page is long, so only what changed is shown:\n" + changed, nil
	})
}

// show reads the page and returns what pick picks from it.
func (b *Browser) show(a *action, pick func(now *outline, limit int) (string, error)) (View, error) {
	t, err := a.ready()
	if err != nil {
		return View{}, err
	}
	v := View{URL: t.address(), Unfinished: a.unfinished, Refused: a.refused}
	var now *outline
	if !t.stuck {
		now, err = a.look(t, b.refs)
	}
	switch {
	case errors.Is(err, errSlow), errors.Is(err, errComing):
		v.Unfinished = "The page could not be read: " + err.Error() + "."
	case err != nil:
		return View{}, err
	case now == nil:
		v.Unfinished = "The page could not be read: " + errStuck.Error() + "."
	default:
		v.Title, v.URL = now.title(), t.address()
		if t.lost != "" {
			v.Unfinished = strings.TrimSpace(v.Unfinished + " The browser could not load this page and shows an error of its own. " + noServer)
		}
	}
	v.Outside = a.e.elsewhere(a.ctx)
	a.e.mu.Lock()
	v.Notices, v.Problems = fit(a.e.notices.take(), maxReport/2), fit(a.e.problems.take(), maxReport/2)
	a.e.mu.Unlock()
	if now == nil {
		return v, nil
	}
	v.Outline, err = pick(now, maxView-len(v.String()))
	if err != nil {
		return View{}, err
	}
	if v.Outline == "" {
		v.Outline = "The page shows nothing.\n"
	}
	return v, nil
}

// fit returns the first lines that fit into limit bytes.
func fit(lines []string, limit int) []string {
	size := 0
	for i, line := range lines {
		if size += len(line) + len("Note: \n"); size > limit {
			return append(lines[:i:i], fmt.Sprintf("and %d more", len(lines)-i))
		}
	}
	return lines
}
