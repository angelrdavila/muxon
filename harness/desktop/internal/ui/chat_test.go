package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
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
	for _, want := range []string{"Fix the failing test", "Read ", "Edit ", "Checks passed"} {
		if !strings.Contains(text, want) {
			t.Errorf("the window does not show %q:\n%s", want, text)
		}
	}
	if w.chat.prompt.Busy() || len(w.problems()) > 0 {
		t.Errorf("busy %t, errors %v", w.chat.prompt.Busy(), w.problems())
	}
}

type endless struct{ provider.Provider }

func (endless) Complete(ctx context.Context, _ provider.Request) (provider.Response, error) {
	<-ctx.Done()
	return provider.Response{}, ctx.Err()
}

// begun is a model that thinks forever, and closes called when it is asked first.
type begun struct {
	endless
	called chan struct{}
	once   *sync.Once
}

func (b begun) Complete(ctx context.Context, request provider.Request) (provider.Response, error) {
	b.once.Do(func() { close(b.called) })
	return b.endless.Complete(ctx, request)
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
	first := w.chat.shown[0].id
	if err := w.ui.ScrollTo("messages::viewport", 0, 0); err != nil {
		t.Fatal(err)
	}
	w.wait("earlier messages", func() bool { return len(w.chat.shown) > loaded })
	if err := w.chat.scroller.ScrollToMessage(first); err != nil {
		t.Errorf("the first loaded message is gone: %v", err)
	}
	if ids := w.chat.scroller.State().MessageIDs; len(ids) != len(w.chat.shown) || ids[0] != w.chat.shown[0].id {
		t.Errorf("the list starts with %s, want %s", ids[0], w.chat.shown[0].id)
	}
	w.feed(app.AssistantText{Text: "one more"})
	w.chat.scroller.JumpToLatest()
	w.layout()
	w.feed(app.AssistantText{Text: "and another"})
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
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
