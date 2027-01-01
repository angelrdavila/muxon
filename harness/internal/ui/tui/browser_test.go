package tui

import (
	"encoding/json"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/director"
)

// TestBrowserCallsInTheTranscript checks that a call says what it does, without what the
// model types.
func TestBrowserCallsInTheTranscript(t *testing.T) {
	t.Parallel()
	m := sessionModel(t.TempDir())
	t.Cleanup(m.session.Close)
	args := json.RawMessage(`{"action":"type","ref":"e2","text":"hunter2","key":"Enter"}`)
	act := director.ToolActivity{ID: "1", Name: "browser", Args: args}
	m.applyTool(act)
	if text := m.transcriptText(); !strings.Contains(text, "Type into e2 and press Enter") {
		t.Errorf("a running call is shown as:\n%s", text)
	}
	act.Done, act.OK, act.Output = true, true, "Typed into textbox \"Password\" and pressed Enter\nPage: http://localhost/"
	m.applyTool(act)
	updated, _ := m.Update(tea.WindowSizeMsg{Width: 120, Height: 24})
	text := updated.View()
	if !strings.Contains(text, `Typed into textbox "Password" and pressed Enter`) || strings.Contains(text, "hunter2") {
		t.Errorf("a finished call is shown as:\n%s", text)
	}
}
