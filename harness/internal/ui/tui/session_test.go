package tui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestSlashSession(t *testing.T) {
	tests := []struct {
		name    string
		command string
		copyErr error
		trace   bool
		want    string
	}{
		{name: "copied", command: "/session", trace: true, want: "copied to clipboard"},
		{name: "alias", command: "/id", trace: true, want: "copied to clipboard"},
		{name: "no clipboard", command: "/session", copyErr: errors.New("no clipboard tool"), trace: true, want: "could not copy: no clipboard tool"},
		{name: "before the first goal", command: "/session", want: "no trace yet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var copied string
			original := writeClipboard
			writeClipboard = func(text string) error {
				copied = text
				return tt.copyErr
			}
			t.Cleanup(func() { writeClipboard = original })

			m := sessionModel(t.TempDir())
			if tt.trace {
				if err := os.MkdirAll(filepath.Dir(m.session.TracePath()), 0o755); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(m.session.TracePath(), nil, 0o600); err != nil {
					t.Fatal(err)
				}
			}
			m.input.SetValue(tt.command)
			updated, cmd := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
			if cmd == nil {
				t.Fatalf("Update(%s) cmd = nil, want copy", tt.command)
			}
			updated, _ = updated.Update(cmd())
			m = updated.(Model)

			if copied != m.opt.SessionID {
				t.Errorf("copied %q, want %q", copied, m.opt.SessionID)
			}
			got := m.transcriptText()
			if !strings.Contains(got, m.opt.SessionID) || !strings.Contains(got, tt.want) {
				t.Errorf("transcript = %q, want the session id and %q", got, tt.want)
			}
			if strings.Contains(got, m.session.TracePath()) != tt.trace {
				t.Errorf("transcript = %q, trace path shown = %t, want %t", got, !tt.trace, tt.trace)
			}
			if (m.exitText() != "") != tt.trace {
				t.Errorf("exitText() = %q, trace exists = %t", m.exitText(), tt.trace)
			}
		})
	}
}

func TestWelcomeFitsDefaultTerminal(t *testing.T) {
	t.Parallel()
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
	if got := strings.Count(m.View(), "\n") + 1; got > m.height {
		t.Errorf("View() has %d lines, want at most %d", got, m.height)
	}
}

func TestWelcomeFitsEveryHeight(t *testing.T) {
	t.Parallel()
	const more = "/help shows all"
	for height := 12; height <= 40; height++ {
		m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
		updated, _ := m.Update(tea.WindowSizeMsg{Width: 80, Height: height})
		view := updated.View()
		if got := strings.Count(view, "\n") + 1; got > height {
			t.Errorf("View() has %d lines at a height of %d", got, height)
		}
		all := !slices.ContainsFunc(commandDocs, func(c commandDoc) bool { return !strings.Contains(view, c.desc) })
		if all == strings.Contains(view, more) {
			t.Errorf("at a height of %d, all commands are there: %t, but the view is:\n%s", height, all, view)
		}
		if height == 40 && !all {
			t.Errorf("a tall window leaves out commands:\n%s", view)
		}
	}
}

func TestWarnAboutASharedFolder(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	_, release := app.WorkIn(app.SessionOptions{Workspace: dir, ID: "other"}, "Paint it blue")
	defer release()
	m := NewModel(Options{Workspace: dir, Trusted: true, Connection: app.Connection{
		Model: "m0", Manifest: manifest, Provider: scripted.New([]provider.Response{{Text: "Hi."}}),
	}})
	t.Cleanup(m.session.Close)
	for cmd := m.start(func() error { return m.session.Send("Hello") }); m.LastOutcome().State == ""; {
		updated, next := m.Update(cmd())
		m, cmd = updated.(Model), next
	}
	if text := m.transcriptText(); !strings.Contains(text, "warning") || !strings.Contains(text, "Paint it blue") || !strings.Contains(text, "Hi.") {
		t.Errorf("the transcript is:\n%s", text)
	}
}
