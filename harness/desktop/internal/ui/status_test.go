package ui

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

func (w *testWindow) widget(id string) *fluidui.Widget {
	w.t.Helper()
	widget, ok := w.ui.Lookup(id)
	if !ok {
		w.t.Fatalf("no widget %s", id)
	}
	return widget
}

func TestChatIdInTheHeader(t *testing.T) {
	testsession.WithSnapshots(t)
	replies := scripted.FixtureFix()
	for i := range replies {
		replies[i].Usage = provider.Usage{InputTokens: 1000, OutputTokens: 10}
	}
	w := open(t, Options{})
	session := newSession(t, scripted.New(replies))
	w.show(session)
	w.layout()
	if got := w.widget("chat-id").Text; got != session.ID() {
		t.Errorf("before the first goal the header shows %q, want the chat id %q", got, session.ID())
	}
	w.clipboard.text = ""
	w.click("chat-id-copy")
	if w.clipboard.text != session.ID() {
		t.Errorf("the button copied %q, want the chat id %q", w.clipboard.text, session.ID())
	}
	w.submit("Fix the failing test")
	w.wait("result", w.shows("Verified"))
	if text := w.text(); !strings.Contains(text, "Checks, succeeded") {
		t.Errorf("the chat does not show the check:\n%s", text)
	}
	w.openChanges(sessionView)
	w.wait("changes", func() bool { return len(w.changes().found.files) > 0 })
	w.click("changes-undo")
	w.wait("undone", func() bool { return w.chat.chat.Status().State == "" })
}

func TestWaitingLeadsToTheQuestion(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, calling(t, "ask_user", map[string]any{"question": "Which zorp?"}), provider.Response{Text: "Fine."})
	w.show(session)
	w.layout()
	w.submit("ask me")
	w.request()
	w.resize(minWindow)
	w.togglePanel()
	w.layout()
	w.wait("button", func() bool { return !w.widget("status-waiting").Hidden })
	if !w.widget("main").Hidden {
		t.Fatal("the panel does not cover the chat of a narrow window")
	}
	w.click("status-waiting")
	if w.widget("main").Hidden || !w.widget("panel").Hidden {
		t.Error("the button does not lead to the chat")
	}
	if text := w.text(); !strings.Contains(text, "Which zorp?") {
		t.Errorf("the question is not shown:\n%s", text)
	}
	session.Cancel()
	w.wait("end", func() bool { return w.shows("Stopped")() && w.widget("status-waiting").Hidden })
}

func TestConnectionInThePicker(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	if got := w.widget("model").Text; got != "Choose a model" {
		t.Errorf("without a provider: %q", got)
	}
	w.chat.connecting = "zorp"
	w.chat.status.draw()
	w.layout()
	if got := w.widget("model").Text; got != "Connecting to zorp" {
		t.Errorf("while connecting: %q", got)
	}
	w.reconnect(w.chat.session, "zorp")
	w.wait("failure", func() bool { return w.widget("model").Text == "Choose a model" })
	if text := w.text(); !strings.Contains(text, "Could not connect to zorp") {
		t.Errorf("the chat does not tell about it:\n%s", text)
	}
}
