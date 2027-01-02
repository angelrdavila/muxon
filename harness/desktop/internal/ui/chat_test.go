package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

func TestGoalInTheWindow(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, scripted.New(scripted.FixtureFix())))
	w.layout()
	w.chat.prompt.SetValue("Fix the failing test")
	if !w.chat.prompt.Submit() {
		t.Fatal("the prompt did not submit")
	}
	w.wait("result", func() bool { return strings.Contains(w.text(), "Verified") })
	text := w.text()
	for _, want := range []string{"Fix the failing test", "Read ", "Edit ", "Checks", "passed · go test"} {
		if !strings.Contains(text, want) {
			t.Errorf("the window does not show %q:\n%s", want, text)
		}
	}
	if w.chat.prompt.Busy() || len(w.problems()) > 0 {
		t.Errorf("busy %t, errors %v", w.chat.prompt.Busy(), w.problems())
	}
}

func TestRunningCheck(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	command := []string{"zorp", "check"}
	w.feed(app.GoalStarted{Text: "hello"}, app.AssistantText{Text: "All done."}, app.CheckStarted{Command: command, At: time.Now().Add(-time.Hour)})
	id := w.chat.shown[2].id
	if text := w.text(); !strings.Contains(text, "Checks, running") || !strings.Contains(text, "running for 1h0m") {
		t.Errorf("while the check runs:\n%s", text)
	}
	before := w.text()
	w.wait("later time", func() bool { text := w.text(); return text != before && strings.Contains(text, "running for 1h0m") })
	w.feed(app.CheckFinished{Result: verifier.Result{Command: command, Passed: true, Excerpt: "zorp is fine"}})
	if text := w.text(); !strings.Contains(text, "Checks, succeeded") || strings.Contains(text, "running for") || w.chat.shown[2].id != id {
		t.Errorf("after the check:\n%s", text)
	}
	w.click(id + "::header")
	if !w.ui.Visible(id + "::output") {
		t.Errorf("the output is not shown:\n%s", w.text())
	}
}

type endless struct{ provider.Provider }

func (endless) Complete(ctx context.Context, _ provider.Request) (provider.Response, error) {
	<-ctx.Done()
	return provider.Response{}, ctx.Err()
}

// begun is a model that thinks forever after it has written says, and closes called when it is
// asked first.
type begun struct {
	endless
	says   string
	called chan struct{}
	once   *sync.Once
}

func (b begun) Complete(ctx context.Context, request provider.Request) (provider.Response, error) {
	b.once.Do(func() { close(b.called) })
	if b.says != "" && request.OnDelta != nil {
		request.OnDelta(provider.Delta{Text: b.says})
	}
	return b.endless.Complete(ctx, request)
}

// held is a model that goes on after a tool only once release is closed.
type held struct {
	provider.Provider
	release chan struct{}
}

func (h held) Complete(ctx context.Context, request provider.Request) (provider.Response, error) {
	if request.OnDelta != nil && slices.ContainsFunc(request.Messages, func(m provider.Message) bool { return m.Role == "tool" }) {
		select {
		case <-h.release:
		case <-ctx.Done():
			return provider.Response{}, ctx.Err()
		}
	}
	return h.Provider.Complete(ctx, request)
}

func TestStop(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, endless{scripted.New(nil)}))
	w.layout()
	w.chat.prompt.SetValue("think forever")
	w.chat.prompt.Submit()
	w.wait("Stop button", func() bool { return w.chat.prompt.Busy() })
	w.click("prompt::stop")
	w.wait("end", func() bool { return !w.chat.prompt.Busy() })
	if text := w.text(); !strings.Contains(text, "Stopped") {
		t.Errorf("after Stop:\n%s", text)
	}
}

func TestSendKeepsTheTextWhenItFails(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	w.chat.prompt.SetValue("do it")
	w.chat.prompt.Submit()
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if got := w.chat.prompt.Value(); got != "do it" {
		t.Errorf("prompt %q, errors %v", got, w.problems())
	}
}

// feed shows events as if the session had sent them.
func (w *testWindow) feed(events ...app.Event) {
	w.t.Helper()
	for _, ev := range events {
		w.chat.chat.Apply(ev)
	}
	w.chat.sync()
	w.layout()
}

func reading(id, path string, done bool) app.Event {
	return app.ToolActivity{ToolActivity: director.ToolActivity{ID: id, Name: "read", Args: json.RawMessage(`{"path":"` + path + `"}`), Done: done, OK: done, Output: "x"}}
}

func TestRowsChangeInPlace(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	piece := func(text, thinking string) app.Event {
		return app.AssistantDelta{Delta: provider.Delta{Text: text, Reasoning: thinking}}
	}
	reset := app.AssistantDelta{Delta: provider.Delta{Reset: true}}
	w.feed(app.GoalStarted{Text: "hello"}, piece("", "let me see"))
	if !strings.Contains(w.text(), "Thinking") {
		t.Errorf("no reasoning:\n%s", w.text())
	}
	w.feed(piece("One ", ""), piece("two", ""))
	reply := w.chat.shown[1].id
	w.feed(reset, app.AssistantText{Text: "One two **three**"})
	if text := w.text(); !strings.Contains(text, "three") || strings.Contains(text, "Thinking") || w.chat.shown[1].id != reply {
		t.Errorf("after the reply:\n%s", text)
	}
	w.click(reply + "-copy")
	if w.clipboard.text != "One two **three**" {
		t.Errorf("copied %q", w.clipboard.text)
	}

	w.feed(piece(`{"tool": "read"`, ""))
	w.feed(reset, reading("1", "a.zz", false))
	if text := w.text(); strings.Contains(text, `{"tool"`) || !strings.Contains(text, "Read a.zz") {
		t.Errorf("after a tool call:\n%s", text)
	}
	w.feed(reading("1", "a.zz", true), reading("2", "b.zz", false))
	w.feed(reading("2", "b.zz", true))
	if text := w.text(); !strings.Contains(text, "Read 2 files") {
		t.Errorf("after two reads:\n%s", text)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestLongChat(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	const total = 500
	var all []app.Event
	for i := range total {
		all = append(all, app.AssistantText{Text: fmt.Sprintf("Message %d.\n\nMore text.\n\nAnd more.", i)})
	}
	w.feed(all...)
	w.feed(app.AssistantText{Text: "the last one"})
	if n := len(w.chat.shown); n > 100 {
		t.Errorf("%d messages are loaded", n)
	}
	if !w.chat.scroller.State().AtLatest {
		t.Error("the newest message is not in view")
	}
	loaded := len(w.chat.shown)
	first := holderID(w.chat.shown[0].id)
	if err := w.ui.ScrollTo("messages::viewport", 0, 0); err != nil {
		t.Fatal(err)
	}
	w.wait("earlier messages", func() bool { return len(w.chat.shown) > loaded })
	if err := w.chat.scroller.ScrollToMessage(first); err != nil {
		t.Errorf("the first loaded message is gone: %v", err)
	}
	if ids := w.chat.scroller.State().MessageIDs; len(ids) != len(w.chat.shown) || ids[0] != holderID(w.chat.shown[0].id) {
		t.Errorf("the list starts with %s, want %s", ids[0], holderID(w.chat.shown[0].id))
	}
	w.feed(app.AssistantText{Text: "one more"})
	w.chat.scroller.JumpToLatest()
	w.layout()
	w.feed(app.AssistantText{Text: "and another"})
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

// TestScrollThroughALongChat reads a long chat up to its start and back.
func TestScrollThroughALongChat(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	const total = 400
	var all []app.Event
	for i := range total {
		all = append(all, app.AssistantText{Text: fmt.Sprintf("Message %d.", i) + strings.Repeat("\n\nMore text.", i%7)})
	}
	w.feed(all...)
	c := w.chat
	place := func() (string, float64) {
		seen, _ := w.ui.PartBounds("messages::viewport", fluidui.Rect{})
		for _, shown := range c.shown {
			if at, _ := w.ui.PartBounds(shown.id, fluidui.Rect{}); at.Y >= seen.Y {
				return shown.id, at.Y
			}
		}
		t.Fatal("nothing is in view")
		return "", 0
	}
	scroll := func(by float64, done func() bool) {
		t.Helper()
		for step := 0; !done(); step++ {
			if step == 3000 {
				t.Fatalf("the end is not reached; %d messages are loaded", len(c.shown))
			}
			if err := w.ui.ScrollTo("messages::viewport", 0, c.scroller.State().Offset.Y+by); err != nil {
				t.Fatal(err)
			}
			id, y := place()
			w.layout()
			w.layout()
			if at, ok := w.ui.PartBounds(id, fluidui.Rect{}); !ok || at.Y < y-1 || at.Y > y+1 {
				t.Fatalf("at step %d, message %s went from %v to %v", step, id, y, at.Y)
			}
			if n := len(c.shown); n > 100 || n != len(c.loaded.Rows()) || n != len(c.scroller.State().MessageIDs) {
				t.Fatalf("%d messages are shown, %d loaded and %d in the list", n, len(c.loaded.Rows()), len(c.scroller.State().MessageIDs))
			}
		}
	}
	scroll(-150, func() bool {
		before, _ := c.loaded.Hidden()
		return before == 0 && c.scroller.State().Offset.Y == 0
	})
	if !strings.Contains(w.text(), "Message 0.") || c.scroller.State().FollowEnabled {
		t.Error("the first message is not loaded, or the chat follows the newest one")
	}
	id, y := place()
	w.feed(app.AssistantText{Text: "one while reading"})
	if at, _ := w.ui.PartBounds(id, fluidui.Rect{}); at.Y != y || strings.Contains(w.text(), "one while reading") {
		t.Error("a new message moved the user or was loaded far away")
	}
	scroll(150, func() bool { return c.loaded.Newest() && c.scroller.State().Following })
	w.feed(app.AssistantText{Text: "the last one"})
	if !strings.Contains(w.text(), "the last one") || !c.scroller.State().AtLatest {
		t.Error("the chat does not follow new messages again")
	}
	scroll(-150, func() bool { return !c.loaded.Newest() })
	c.toNewest()
	w.layout()
	if at := c.scroller.State(); !at.AtLatest || !at.Following || !c.loaded.Newest() {
		t.Errorf("toNewest() ends at %+v", at.Offset)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

// TestWheelThroughALongChat turns the wheel without a rest, up to the first message and back to
// the last one, while others load. A fast wheel is past the last loaded message before that.
func TestWheelThroughALongChat(t *testing.T) {
	for name, reduced := range map[string]bool{"smooth": false, "reduced motion": true} {
		for _, turn := range []float64{40, 400} {
			t.Run(fmt.Sprintf("%s, %v pixels a turn", name, turn), func(t *testing.T) { wheelThroughALongChat(t, reduced, turn) })
		}
	}
}

func wheelThroughALongChat(t *testing.T, reducedMotion bool, pixels float64) {
	w := open(t, Options{})
	w.ui.ReducedMotion = reducedMotion
	w.show(newSession(t, nil))
	w.layout()
	var all []app.Event
	for i := range 200 {
		all = append(all, app.AssistantText{Text: fmt.Sprintf("Message %d.\n\nMore text.", i)})
	}
	w.feed(all...)
	seen, _ := w.ui.PartBounds("messages::viewport", fluidui.Rect{W: 600, H: 400})
	wheel := func(pixels float64, arrived func() bool) {
		t.Helper()
		still := 0
		for turn := 0; !arrived(); turn++ {
			if turn == 5000 {
				t.Fatal("the end is not reached")
			}
			before := w.chat.scroller.State().Offset
			w.ui.Wheel(seen.X+seen.W/2, seen.Y+seen.H/2, 0, pixels)
			w.ui.StepScroll(1. / 60)
			moved := w.chat.scroller.State().Offset != before
			w.layout()
			if moved {
				still = 0
			} else if still++; still > 5 {
				t.Fatalf("at turn %d of %v pixels, the chat ignores the wheel", turn, pixels)
			}
		}
	}
	wheel(-pixels, func() bool { before, _ := w.chat.loaded.Hidden(); return before == 0 })
	wheel(pixels, func() bool { _, after := w.chat.loaded.Hidden(); return after == 0 && w.chat.scroller.State().AtLatest })
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

// TestFarMessagesSleep has no contents in the list for messages far from the user, except for
// the one with the focus.
func TestFarMessagesSleep(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	var all []app.Event
	for i := range w.chat.loaded.Page() {
		all = append(all, app.AssistantText{Text: fmt.Sprintf("Message %d.", i) + strings.Repeat("\n\nMore text.", 8)})
	}
	w.feed(all...)
	w.layout()
	awake := func(at int) bool { return w.ui.Visible(w.chat.shown[at].id) }
	scroll := func(y float64) {
		t.Helper()
		if err := w.ui.ScrollTo("messages::viewport", 0, y); err != nil {
			t.Fatal(err)
		}
		w.layout()
		w.layout()
	}
	last := len(w.chat.shown) - 1
	if awake(0) || !awake(last) {
		t.Errorf("at the end, the first message is awake: %t, and the last one: %t", awake(0), awake(last))
	}
	height := w.chat.scroller.State().ContentHeight
	if err := w.ui.Focus(w.chat.shown[last].id + "-copy"); err != nil {
		t.Fatal(err)
	}
	scroll(0)
	if !awake(0) || awake(last/2) || !awake(last) || !strings.Contains(w.text(), "Message 0.") {
		t.Errorf("at the start, awake are the first message: %t, one in the middle: %t, the one with the focus: %t", awake(0), awake(last/2), awake(last))
	}
	if now := w.chat.scroller.State().ContentHeight; now != height {
		t.Errorf("the messages take %v pixels, and %v before", now, height)
	}
	w.ui.Blur()
	scroll(1)
	if awake(last) {
		t.Error("the last message is awake without the focus")
	}
}

// TestShortMessagesFillATallWindow has more messages than those that load at first, which do not
// fill the window. The user could not scroll to the others.
func TestShortMessagesFillATallWindow(t *testing.T) {
	w := open(t, Options{})
	w.screen.H = 4000
	w.show(newSession(t, nil))
	w.layout()
	for i := range 400 {
		w.chat.chat.Note(fmt.Sprintf("Note %d", i), false)
	}
	w.chat.sync()
	for range 200 {
		w.layout()
	}
	at := w.chat.scroller.State()
	if at.ContentHeight <= at.ViewportHeight || !at.AtLatest {
		t.Errorf("%d messages take %v of %v pixels, at the newest: %t", len(w.chat.shown), at.ContentHeight, at.ViewportHeight, at.AtLatest)
	}
	for i := range 300 {
		w.feed(app.AssistantText{Text: fmt.Sprintf("Message %d", i)})
	}
	if at := w.chat.scroller.State(); at.ContentHeight <= at.ViewportHeight || at.ContentHeight > at.ViewportHeight+2*keepNear || !at.AtLatest {
		t.Errorf("after 300 more, %d messages take %v of %v pixels, at the newest: %t", len(w.chat.shown), at.ContentHeight, at.ViewportHeight, at.AtLatest)
	}
}

// TestUnloadedMessagesComeBack goes far away from messages that the user changed, and back.
func TestUnloadedMessagesComeBack(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	var all []app.Event
	for i := range 100 {
		all = append(all, app.AssistantText{Text: fmt.Sprintf("Message %d.\n\nMore text.", i)})
	}
	w.feed(append(all, reading("1", "a.zz", true), app.QuestionAsked{ID: "q", Text: "Which color?"})...)
	last := len(w.chat.shown) - 1
	tools, question := w.chat.shown[last-1].id, w.chat.shown[last].id
	w.click("call-1::header")
	if !w.ui.Visible("call-1::output") {
		t.Fatalf("the output is not open:\n%s", w.text())
	}
	field := question + "-answer::input"
	if err := w.ui.Focus(field); err != nil {
		t.Fatal(err)
	}
	w.typeText("Dark re")
	w.ui.Blur()
	for step := 0; ; step++ {
		if before, _ := w.chat.loaded.Hidden(); before == 0 {
			break
		}
		if step == 500 {
			t.Fatalf("the start is not reached; %d messages are loaded", len(w.chat.shown))
		}
		if err := w.ui.ScrollTo("messages::viewport", 0, 0); err != nil {
			t.Fatal(err)
		}
		w.layout()
	}
	for _, id := range []string{tools, question} {
		if _, ok := w.ui.Lookup(id); ok {
			t.Fatalf("%s is still loaded at the start, with %d messages", id, len(w.chat.shown))
		}
	}
	w.chat.toNewest()
	w.layout()
	w.layout()
	if !w.ui.Visible("call-1::output") {
		t.Errorf("the output is closed after coming back:\n%s", w.text())
	}
	if typed, ok := w.ui.Lookup(field); !ok || typed.Text != "Dark re" {
		t.Errorf("the answer that was typed is %q after coming back", typed.Text)
	}
}

// TestReadWhileTheChatGrows stays at an earlier message during a long goal.
func TestReadWhileTheChatGrows(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	add := func(n int) {
		for i := range n {
			w.feed(app.AssistantText{Text: fmt.Sprintf("Message %d.\n\nMore text.", i)})
		}
	}
	add(60)
	if err := w.ui.ScrollTo("messages::viewport", 0, 1500); err != nil {
		t.Fatal(err)
	}
	w.layout()
	offset := w.chat.scroller.State().Offset
	add(200)
	if n := len(w.chat.shown); n > 100 || w.chat.scroller.State().Offset != offset {
		t.Errorf("%d messages are loaded, and the user went from %v to %v", n, offset, w.chat.scroller.State().Offset)
	}
	w.feed(app.QuestionAsked{ID: "q", Text: "Which color?"})
	w.chat.showRequest()
	w.layout()
	if !strings.Contains(w.text(), "Which color?") || len(w.problems()) > 0 {
		t.Errorf("the question is not shown, errors %v", w.problems())
	}
}

func TestOpenAnotherSession(t *testing.T) {
	w := open(t, Options{})
	for range 3 {
		w.show(newSession(t, nil))
		w.layout()
		w.feed(app.GoalStarted{Text: "hello"}, app.AssistantText{Text: "hi"})
	}
	if len(w.chat.shown) != 2 || len(w.problems()) > 0 {
		t.Errorf("%d rows, errors %v", len(w.chat.shown), w.problems())
	}
}

func TestWebLink(t *testing.T) {
	t.Parallel()
	for link, want := range map[string]string{
		"https://example.com/a?b=c#d": "https://example.com/a?b=c#d", "HTTP://example.com": "http://example.com", "mailto:a@example.com": "mailto:a@example.com",
		"https:": "", "file:///c:/x.exe": "", "javascript:alert(1)": "", "ms-settings:about": "", "zorp://x": "", "main.go": "", "C:\\x.exe": "", "": "", "\x00": "",
	} {
		if got := webLink(link); got != want {
			t.Errorf("webLink(%q) = %q, want %q", link, got, want)
		}
	}
}

func TestArgumentsText(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{
		`{"path":"a.zz","n":3,"list":["x","y"]}`: "path: a.zz\nn: 3\nlist: [\"x\",\"y\"]",
		`{"path":"a.zz","content":"one\ntwo\n"}`: "path: a.zz\ncontent:\none\ntwo\n",
		`[1]`:                                    "[1]", `{"a":`: `{"a":`, ``: "",
	} {
		if got := argumentsText(json.RawMessage(args)); got != want {
			t.Errorf("argumentsText(%s) = %q, want %q", args, got, want)
		}
	}
}
