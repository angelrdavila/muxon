package ui

import (
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func calling(t *testing.T, name string, args any) provider.Response {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: name, Name: name, Arguments: raw}}, FinishReason: "tool_calls"}
}

// askingSession returns a session whose model gives those replies. It asks before it
// runs a command.
func askingSession(t *testing.T, replies ...provider.Response) (*app.Session, *scripted.Provider) {
	t.Helper()
	model := scripted.New(replies)
	return newSession(t, model), model
}

func (w *testWindow) submit(text string) {
	w.t.Helper()
	w.chat.prompt.SetValue(text)
	if !w.chat.prompt.Submit() {
		w.t.Fatal("the prompt did not submit")
	}
	w.sent()
}

// sent waits until a goal that was sent starts, or the user is told why not.
func (w *testWindow) sent() {
	w.t.Helper()
	l := w.chat.liveSession
	w.wait("end of the wait for the folder", func() bool { return l.waiting == nil })
}

// request returns the ID of the row of the open request.
func (w *testWindow) request() string {
	w.t.Helper()
	w.wait("request", func() bool { return w.chat.chat.Open() != nil })
	return w.chat.chat.Open().ID
}

// typeText presses keys the way a person does.
func (w *testWindow) typeText(text string) {
	w.t.Helper()
	for _, r := range text {
		w.ui.TextInput(string(r))
	}
	w.layout()
}

func TestCommandCard(t *testing.T) {
	const strange = "**bold** `x`\n\x1b[31mred\u202e"
	for _, tt := range []struct {
		name   string
		answer func(w *testWindow, row string)
		shown  string
		told   string
	}{
		{"allowed", func(w *testWindow, row string) { w.click(row + "-card::option:1") }, "Allow once", "go version"},
		{"refused", func(w *testWindow, row string) { w.click(row + "-card::option:0") }, "Don't run it", "did not allow"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := open(t, Options{})
			session, model := askingSession(t, calling(t, "shell", map[string]any{"argv": []string{"go", "version"}}), provider.Response{Text: "Go."})
			w.show(session)
			w.layout()
			w.submit("which go?")
			row := w.request()
			if text := w.text(); !strings.Contains(text, "Run this command?") || !strings.Contains(text, "go version") || !strings.Contains(text, "in the project folder") {
				t.Errorf("the card does not show the command:\n%s", text)
			}
			tt.answer(w, row)
			w.wait("end", func() bool { return !w.chat.session.Running() && !w.chat.prompt.Busy() })
			if text := w.text(); !strings.Contains(text, tt.shown) {
				t.Errorf("after the answer:\n%s", text)
			}
			requests := model.Requests()
			raw, err := json.Marshal(requests[len(requests)-1].Messages)
			if err != nil || !strings.Contains(string(raw), tt.told) {
				t.Errorf("the model was not told %q: %s, %v", tt.told, raw, err)
			}
			if len(w.problems()) > 0 {
				t.Errorf("errors: %v", w.problems())
			}
		})
	}
	t.Run("strange text", func(t *testing.T) {
		w := open(t, Options{})
		session, _ := askingSession(t)
		w.show(session)
		w.layout()
		w.feed(app.CommandAsked{ID: "9", CommandRequest: tools.CommandRequest{Argv: []string{"zorp", strange}, Dir: "a b", WebContent: true}})
		text := w.text()
		for _, want := range []string{"zorp \"**bold** `x`\\n\\x1b[31mred\\u202e\"", `in "a b"`, "check this command carefully"} {
			if !strings.Contains(text, want) {
				t.Errorf("the card does not show %q:\n%s", want, text)
			}
		}
		if strings.ContainsAny(text, "\x1b\u202e") || strings.Contains(text, "without asking\n") && strings.Contains(text, autoWarning) {
			t.Errorf("the card shows what it must not:\n%q", text)
		}
	})
}

func TestSiteCard(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(rw, "It says hello.") }))
	defer server.Close()
	for _, tt := range []struct {
		name   string
		answer func(w *testWindow, row string)
		shown  string
		told   string
	}{
		{"allowed", func(w *testWindow, row string) { w.click(row + "-card::option:1") }, "Allow once", "It says hello."},
		{"refused", func(w *testWindow, row string) { w.click(row + "-card::option:0") }, "Don't open it", "did not allow"},
		{"told what to do instead", func(w *testWindow, row string) {
			if err := w.ui.Focus(row + "-instead::input"); err != nil {
				w.t.Fatal(err)
			}
			w.typeText("read the docs folder")
			w.click(row + "-instead::submit")
		}, "Refused: read the docs folder", "read the docs folder"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := open(t, Options{})
			session, model := askingSession(t, calling(t, "fetch", map[string]any{"url": server.URL + "/a b"}), provider.Response{Text: "Read."})
			w.show(session)
			w.layout()
			w.submit("what does it say?")
			row := w.request()
			if text := w.text(); !strings.Contains(text, "Open this site?") || !strings.Contains(text, server.URL+"/a%20b") || !strings.Contains(text, "site: "+server.URL) {
				t.Errorf("the card does not show the address:\n%s", text)
			}
			tt.answer(w, row)
			w.wait("end", func() bool { return !w.chat.session.Running() && !w.chat.prompt.Busy() })
			if text := w.text(); !strings.Contains(text, tt.shown) {
				t.Errorf("after the answer:\n%s", text)
			}
			requests := model.Requests()
			raw, err := json.Marshal(requests[len(requests)-1].Messages)
			if err != nil || !strings.Contains(string(raw), tt.told) {
				t.Errorf("the model was not told %q: %s, %v", tt.told, raw, err)
			}
			if len(w.problems()) > 0 {
				t.Errorf("errors: %v", w.problems())
			}
		})
	}
	t.Run("looks like another site", func(t *testing.T) {
		address, err := security.ParseAddress("https://p\u0430ypal.example/\u202e")
		if err != nil {
			t.Fatal(err)
		}
		w := open(t, Options{})
		session, _ := askingSession(t)
		w.show(session)
		w.layout()
		w.feed(app.SiteAsked{ID: "9", SiteRequest: tools.SiteRequest{Address: address, WebContent: true}})
		text := w.text()
		for _, want := range []string{"https://xn--pypal-4ve.example/%E2%80%AE", `p\u0430ypal.example`, "check this address carefully"} {
			if !strings.Contains(text, want) {
				t.Errorf("the card does not show %q:\n%s", want, text)
			}
		}
		if strings.ContainsAny(text, "\u0430\u202e") {
			t.Errorf("the card shows what it must not:\n%q", text)
		}
	})
}

func TestCardDoesNotTakeTheFocus(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, calling(t, "shell", map[string]any{"argv": []string{"go", "version"}}), provider.Response{Text: "Go."})
	w.show(session)
	w.layout()
	w.submit("which go?")
	w.typeText("half a sen")
	w.request()
	w.typeText("tence")
	if err := w.ui.KeyDownWithModifiers(fluidui.KeyEnter, fluidui.Modifiers{}); err != nil {
		t.Fatal(err)
	}
	w.layout()
	if got := w.chat.prompt.Value(); got != "half a sentence" || w.ui.Focused() != "prompt::input" || w.chat.chat.Open() == nil {
		t.Errorf("prompt %q, focus %q, still open %t", got, w.ui.Focused(), w.chat.chat.Open() != nil)
	}
	w.click("prompt::stop")
	w.wait("end", func() bool { return !w.chat.prompt.Busy() })
	if text := w.text(); !strings.Contains(text, unanswered) {
		t.Errorf("after Stop:\n%s", text)
	}
}

func TestQuestionCard(t *testing.T) {
	for _, tt := range []struct {
		name, want string
		answer     func(w *testWindow, row string)
	}{
		{"choice", "use the old one", func(w *testWindow, row string) { w.click(row + "-choice-1") }},
		{"own answer", "neither of them", func(w *testWindow, row string) {
			if err := w.ui.Focus(row + "-answer::input"); err != nil {
				w.t.Fatal(err)
			}
			w.typeText("neither of them")
			w.click(row + "-answer::submit")
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			w := open(t, Options{})
			session, model := askingSession(t,
				calling(t, "ask_user", map[string]any{"question": "Which **one**?", "choices": []string{"use the new one", "use the old one"}}),
				provider.Response{Text: "Fine."})
			w.show(session)
			w.layout()
			w.submit("choose")
			row := w.request()
			if text := w.text(); !strings.Contains(text, "Which **one**?") || !strings.Contains(text, "use the new one") {
				t.Errorf("the card does not show the question:\n%s", text)
			}
			tt.answer(w, row)
			w.wait("end", func() bool { return !w.chat.prompt.Busy() })
			if text := w.text(); !strings.Contains(text, "You answered: "+tt.want) {
				t.Errorf("after the answer:\n%s", text)
			}
			requests := model.Requests()
			raw, err := json.Marshal(requests[len(requests)-1].Messages)
			if err != nil || !strings.Contains(string(raw), tt.want) {
				t.Errorf("the model was not told %q: %s, %v", tt.want, raw, err)
			}
			if len(w.problems()) > 0 {
				t.Errorf("errors: %v", w.problems())
			}
		})
	}
}

func TestAutoSwitch(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t)
	w.show(session)
	w.layout()
	visible := func() bool {
		for _, node := range w.ui.AccessibilityTree() {
			if node.WidgetID == "auto-on" {
				return true
			}
		}
		return false
	}
	if visible() {
		t.Error("auto mode shows as on at the start")
	}
	w.click("auto")
	w.layout()
	if !session.Auto() || !visible() {
		t.Errorf("after turning it on: auto %t, shown %t", session.Auto(), visible())
	}
	w.click("auto")
	w.layout()
	if session.Auto() || visible() {
		t.Errorf("after turning it off: auto %t, shown %t", session.Auto(), visible())
	}

	limited := app.NewSession(app.SessionOptions{Workspace: t.TempDir(), Trusted: true, MaxPermission: app.PermissionEdit})
	w.show(limited)
	w.layout()
	w.click("auto")
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if limited.Auto() || visible() {
		t.Error("auto mode is on without the permission")
	}
}

func TestAutoSwitchApprovesTheOpenCommand(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, calling(t, "shell", map[string]any{"argv": []string{"go", "version"}}), provider.Response{Text: "Go."})
	w.show(session)
	w.layout()
	w.submit("which go?")
	w.request()
	w.click("auto")
	w.wait("end", func() bool { return !session.Running() && !w.chat.prompt.Busy() })
	if text := w.text(); !strings.Contains(text, app.AllowAllLabel) || strings.Contains(text, unanswered) {
		t.Errorf("the card does not say that auto mode approved it:\n%s", text)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestAutoSwitchShowsThePause(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t,
		calling(t, "shell", map[string]any{"argv": []string{"go", "help", "https://docs.example/x"}}),
		calling(t, "shell", map[string]any{"argv": []string{"go", "version"}}), provider.Response{Text: "Go."})
	w.show(session)
	w.layout()
	w.click("auto")
	w.submit("look")
	row := w.request()
	if text := w.text(); !strings.Contains(text, "Paused after web content") || !strings.Contains(text, "Auto mode is paused") {
		t.Errorf("the pause is not shown:\n%s", text)
	}
	w.click(row + "-card::option:1")
	w.wait("end", func() bool { return !session.Running() && !w.chat.prompt.Busy() })
	if text := w.text(); strings.Contains(text, "Paused after web content") {
		t.Errorf("the switch still shows the pause after the goal:\n%s", text)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}
