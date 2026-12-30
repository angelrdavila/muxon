package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

func pressKey(t *testing.T, m Model, msg tea.KeyMsg) Model {
	t.Helper()
	updated, _ := m.Update(msg)
	return updated.(Model)
}

func TestAutoModeToggle(t *testing.T) {
	m := sessionModel(t.TempDir())
	shiftTab := tea.KeyMsg{Type: tea.KeyShiftTab}
	m = pressKey(t, m, shiftTab)
	if !m.session.Auto() || m.session.Permission() != "full" || !strings.Contains(m.footerView(76), "auto") {
		t.Fatalf("shift+tab: permission %q, footer %q", m.session.Permission(), m.footerView(76))
	}
	if view := m.View(); !strings.Contains(view, "except after web content") {
		t.Errorf("message is cut off:\n%s", view)
	}
	m.state = director.StateTooling
	m = pressKey(t, m, shiftTab)
	if m.session.Auto() || m.session.Permission() != "edit" {
		t.Fatalf("shift+tab while running: permission %q", m.session.Permission())
	}
	m.state = "idle"
	for _, step := range []struct {
		line string
		want bool
	}{{"/auto", true}, {"/auto on", true}, {"/auto maybe", true}, {"/auto off", false}} {
		updated, _ := m.submit(step.line)
		m = updated.(Model)
		if m.session.Auto() != step.want {
			t.Errorf("%s: auto = %t, want %t", step.line, !step.want, step.want)
		}
	}
}

func TestAutoModeStart(t *testing.T) {
	tests := []struct {
		permission, ceiling string
		start, after        string
	}{
		{"edit", "full", "edit", "full"},
		{"full", "full", "full", "edit"},
		{"edit", "edit", "edit", "edit"},
		{"read-only", "read-only", "read-only", "read-only"},
	}
	for _, tt := range tests {
		m := NewModel(Options{Workspace: t.TempDir(), Trusted: true, Permission: tt.permission, MaxPermission: tt.ceiling})
		if got := m.session.Permission(); got != tt.start {
			t.Errorf("%+v: start = %q", tt, got)
		}
		m = pressKey(t, m, tea.KeyMsg{Type: tea.KeyShiftTab})
		if got := m.session.Permission(); got != tt.after {
			t.Errorf("%+v: after shift+tab = %q", tt, got)
		}
	}
}

func TestIdleHintFitsOneLine(t *testing.T) {
	m := sessionModel(t.TempDir())
	if got := lipgloss.Width(m.activityView()); got > m.contentWidth() {
		t.Errorf("hint is %d wide, room for %d", got, m.contentWidth())
	}
}

func TestRunAllAnswerStopsAsking(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	call := func(id string, argv ...string) provider.Response {
		args, _ := json.Marshal(map[string]any{"argv": argv})
		return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "shell", Arguments: args}}, FinishReason: "tool_calls"}
	}
	m := sessionModel(testutil.CopyFixture(t, "go-failing-test"))
	t.Cleanup(m.session.Close)
	prov := scripted.New([]provider.Response{
		call("1", "go", "version"), call("2", "go", "env", "GOOS"), {Text: "You have Go."},
	})
	setConn(m, func(c *app.Connection) { c.Manifest, c.Provider = manifest, prov })
	m.input.SetValue("which go do I have?")
	updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	model := updated.(Model)
	asked := 0
	for i := 0; i < 200 && cmd != nil; i++ {
		msg := cmd()
		updated, cmd = model.Update(msg)
		model = updated.(Model)
		switch msg.(type) {
		case askUserMsg:
			asked++
			model.input.SetValue("4")
			model = pressKey(t, model, tea.KeyMsg{Type: tea.KeyEnter})
			cmd = listen(model.events)
		case goalDone:
			cmd = nil
		}
	}
	if asked != 1 || !model.session.Auto() || model.LastOutcome().State != director.StateDone {
		t.Fatalf("asked %d times, auto %t, outcome %+v\n%s", asked, model.session.Auto(), model.LastOutcome(), model.transcriptText())
	}
	if got := strings.Count(model.transcriptText(), "go "); got < 2 {
		t.Errorf("both commands should show:\n%s", model.transcriptText())
	}
}
