package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func incognitoModel(t *testing.T) Model {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	made, err := app.NewIncognitoFolder()
	if err != nil {
		t.Fatal(err)
	}
	at := made.SessionOptions()
	m := NewModel(Options{Workspace: at.Workspace, SessionID: at.ID, NoProject: at.NoProject, Claim: at.Claim})
	t.Cleanup(m.shutdown)
	m.width, m.height = 110, 50
	m.layout()
	return m
}

func quits(cmd tea.Cmd) bool {
	if cmd == nil {
		return false
	}
	_, ok := cmd().(tea.QuitMsg)
	return ok
}

func answerModal(t *testing.T, m Model, key string) (Model, tea.Cmd) {
	t.Helper()
	next, cmd := m.Update(tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(key)})
	return next.(Model), cmd
}

func TestIncognitoIsMarked(t *testing.T) {
	m := incognitoModel(t)
	for _, width := range []int{110, 50} {
		if got := m.footerView(width); !strings.Contains(got, app.Incognito) {
			t.Errorf("the line below, %d wide, is %q", width, got)
		}
	}
	if text := m.transcriptText(); !strings.Contains(text, "model provider") || !strings.Contains(text, m.session.Workspace()) {
		t.Errorf("the chat starts with %q", text)
	}
	if text := m.sessionText(nil); !strings.Contains(text, "incognito") {
		t.Errorf("/session = %q", text)
	}
}

func TestIncognitoQuit(t *testing.T) {
	m := incognitoModel(t)
	if _, cmd := m.submit("/exit"); !quits(cmd) {
		t.Error("an empty chat asks before it closes")
	}
	events := make(chan struct{})
	_, stop := m.session.Subscribe(func(ev app.Event) {
		if _, done := ev.(app.GoalFinished); done {
			close(events)
		}
	})
	defer stop()
	m.session.SetConnection(app.Connection{Provider: scripted.New([]provider.Response{{Text: "Roses"}})})
	m.submit("Recite a poem")
	<-events
	file := filepath.Join(m.session.Workspace(), "poem.md")
	if err := os.WriteFile(file, []byte("Roses"), 0o600); err != nil {
		t.Fatal(err)
	}
	next, cmd := m.submit("/exit")
	m = next.(Model)
	if quits(cmd) || m.modal == nil || !strings.Contains(m.View(), "1 file") {
		t.Fatalf("no question about the file: %s", m.View())
	}
	m, cmd = answerModal(t, m, "z")
	if cmd != nil || m.modal == nil {
		t.Error("any key answers the question")
	}
	m, cmd = answerModal(t, m, "k")
	if quits(cmd) || m.modal != nil {
		t.Error("the chat does not stay open")
	}
	next, _ = m.submit("/exit")
	if m, cmd = answerModal(t, next.(Model), "x"); !quits(cmd) {
		t.Error("the chat does not close")
	}
	m.shutdown()
	if found := testutil.FilesWith(t, os.Getenv("MUXON_HOME"), "poem", "Roses", m.session.ID()); len(found) > 0 {
		t.Errorf("muxon's home has something of the chat in %q", found)
	}
	if _, err := os.Stat(file); !os.IsNotExist(err) {
		t.Errorf("the file is still there: %v", err)
	}
	if text := m.exitText(); text != "" {
		t.Errorf("exitText() = %q", text)
	}
}
