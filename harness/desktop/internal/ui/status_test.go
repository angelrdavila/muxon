package ui

import (
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func (w *testWindow) widget(id string) *fluidui.Widget {
	w.t.Helper()
	widget, ok := w.ui.Lookup(id)
	if !ok {
		w.t.Fatalf("no widget %s", id)
	}
	return widget
}

func TestStatusOfAVerifiedGoal(t *testing.T) {
	replies := scripted.FixtureFix()
	for i := range replies {
		replies[i].Usage = provider.Usage{InputTokens: 1000, OutputTokens: 10}
	}
	w := open(t, Options{})
	session := newSession(t, scripted.New(replies))
	conn := session.Connection()
	model, err := conn.Manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	model.Free, model.InputPerM, model.OutputPerM = false, 0, 0
	w.show(session)
	w.layout()
	if got := w.widget("status").Text; got != "Ready" {
		t.Errorf("before the first goal: %q", got)
	}
	w.submit("Fix the failing test")
	w.wait("result", func() bool { return w.widget("status").Text == "Verified" })
	if tone := w.widget("status").Tone; tone != fluidui.ToneSuccess {
		t.Errorf("tone = %q", tone)
	}
	usage := w.widget("usage")
	for _, want := range []string{model.Model, "% of context", "3.0k in (0 cached) / 30 out", "cost unknown"} {
		if !strings.Contains(usage.Text, want) {
			t.Errorf("usage = %q, want %q in it", usage.Text, want)
		}
	}
	w.click("usage")
	for _, want := range []string{"Price of the model: unknown", "whose price muxon does not know"} {
		if text := w.text(); !strings.Contains(text, want) {
			t.Errorf("the details do not show %q:\n%s", want, text)
		}
	}
	if text := w.text(); !strings.Contains(text, "Checks, succeeded") {
		t.Errorf("the chat does not show the check:\n%s", text)
	}

	w.openChanges(sessionView)
	w.wait("changes", func() bool { return len(w.changes().found.files) > 0 })
	w.click("changes-undo")
	w.wait("undone status", func() bool { return w.widget("status").Text == "Ready" })
}

func TestWaitingLeadsToTheQuestion(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, calling(t, "ask_user", map[string]any{"question": "Which zorp?"}), provider.Response{Text: "Fine."})
	w.show(session)
	w.layout()
	w.submit("ask me")
	w.request()
	w.resize(minWindow)
	w.click("panel-toggle")
	w.layout()
	w.wait("button", func() bool { return !w.widget("status-waiting").Hidden && w.widget("status").Hidden })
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
	w.wait("end", func() bool { return w.widget("status").Text == "Stopped" && w.widget("status-waiting").Hidden })
}

func TestConnectionInTheStatus(t *testing.T) {
	w := open(t, Options{})
	w.show(newSession(t, nil))
	w.layout()
	if got := w.widget("usage").Text; got != "No model is connected" {
		t.Errorf("without a provider: %q", got)
	}
	w.chat.connecting = "zorp"
	w.chat.status.draw()
	w.layout()
	if got := w.widget("usage").Text; got != "Connecting to zorp" {
		t.Errorf("while connecting: %q", got)
	}
	w.reconnect(w.chat.session, "zorp")
	w.wait("failure", func() bool { return w.widget("usage").Text == "No model is connected" })
	if text := w.text(); !strings.Contains(text, "Could not connect to zorp") {
		t.Errorf("the chat does not tell about it:\n%s", text)
	}
}

func TestUsageText(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		usage app.Usage
		want  string
	}{
		{app.Usage{}, "zz"},
		{app.Usage{Unpriced: 1}, "zz · 0 in (0 cached) / 0 out · cost unknown"},
		{app.Usage{InputTokens: 2000, OutputTokens: 5, CostUSD: 1, ContextTokens: 50, ContextWindow: 200}, "zz · 25% of context · 2.0k in (0 cached) / 5 out · $1.00"},
	} {
		if got := usageText("zz", tt.usage); got != tt.want {
			t.Errorf("usageText(%+v) = %q, want %q", tt.usage, got, tt.want)
		}
	}
}
