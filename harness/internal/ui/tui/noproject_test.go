package tui

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func TestChatWithoutAProject(t *testing.T) {
	t.Parallel()
	made, err := app.NewChatFolder(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	at := made.SessionOptions()
	m := NewModel(Options{Workspace: at.Workspace, SessionID: at.ID, NoProject: at.NoProject, Claim: at.Claim})
	t.Cleanup(m.session.Close)
	if m.place() != app.NoProject || !m.session.Trusted() {
		t.Errorf("the top says %q; trusted %t", m.place(), m.session.Trusted())
	}
	if text := m.transcriptText(); !strings.Contains(text, m.session.DescribeNoProject()) || strings.Contains(text, "trust") {
		t.Errorf("the transcript starts with:\n%s", text)
	}
	if text := m.sessionText(nil); !strings.Contains(text, at.Workspace) {
		t.Errorf("/session says:\n%s", text)
	}
}
