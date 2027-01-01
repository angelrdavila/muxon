package tui

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func worktreeModel(t *testing.T, settings string) (m Model, project string) {
	t.Helper()
	project = t.TempDir()
	if err := os.WriteFile(filepath.Join(project, "muxon.toml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "commit", "-q", "-m", "x"}} {
		cmd := exec.Command("git", args...)
		cmd.Dir = project
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	w, err := app.NewWorktree(t.Context(), app.WorktreeOptions{Project: project, Trusted: true})
	if err != nil {
		t.Fatal(err)
	}
	at := w.SessionOptions(false)
	m = NewModel(Options{Workspace: at.Workspace, SessionID: at.ID, Worktree: at.Worktree})
	t.Cleanup(m.shutdown)
	return m, project
}

func TestWorktreeIsShown(t *testing.T) {
	t.Parallel()
	m, project := worktreeModel(t, "")
	w := m.session.Worktree()
	if m.session.ID() != filepath.Base(w.Root) || m.session.Project() != project {
		t.Errorf("the session %s is in %+v", m.session.ID(), w)
	}
	for name, text := range map[string]string{"transcript": m.transcriptText(), "/session": m.sessionText(nil), "exit": m.exitText()} {
		if !strings.Contains(text, w.Branch) || !strings.Contains(text, w.Folder) {
			t.Errorf("%s = %q, want the branch and the folder", name, text)
		}
	}
	for line := range strings.Lines(renderTranscript(m.transcript, 40, false)) {
		if width := lipgloss.Width(strings.TrimRight(line, "\n")); width > 40 {
			t.Errorf("a line is %d wide: %q", width, line)
		}
	}
	if got := m.place(); !strings.HasSuffix(got, " · "+w.Branch) || !strings.Contains(got, filepath.Base(project)) {
		t.Errorf("place() = %q", got)
	}
	m = submitLine(t, m, "/clear")
	if !strings.Contains(m.transcriptText(), w.Branch) {
		t.Error("/clear also cleared where the session works")
	}
	m.shutdown()
	if got := m.exitText(); got != "" {
		t.Errorf("the worktree was not used, but exitText() = %q", got)
	}
}

func TestTrustPromptNamesWhatDiffers(t *testing.T) {
	t.Parallel()
	m, project := worktreeModel(t, "")
	if m.modal == nil || m.modal.Notice != app.TrustNotice {
		t.Fatalf("modal = %+v", m.modal)
	}
	if err := os.WriteFile(filepath.Join(project, "muxon.toml"), []byte("[verify]\ncommand = 'zorp'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	w, err := app.NewWorktree(t.Context(), app.WorktreeOptions{Project: project, Trusted: true})
	if err != nil {
		t.Fatal(err)
	}
	other := NewModel(Options{Workspace: w.Folder, Worktree: w})
	t.Cleanup(other.shutdown)
	if view := other.modal.View(); !strings.Contains(view, "muxon.toml") {
		t.Errorf("the question is\n%s", view)
	}
}

func TestSetupLines(t *testing.T) {
	t.Parallel()
	failed := eventMsg(app.WorktreeSetup{Command: "zorp install", Done: true, Error: "exit code 7", Output: "no zorp"})
	if line := failed.(worktreeSetup).line(); !strings.HasPrefix(line, "[error] ") || !strings.Contains(line, "exit code 7") || !strings.HasSuffix(line, "\nno zorp") {
		t.Errorf("line() = %q", line)
	}
	if line := eventMsg(app.WorktreeSetup{Command: "zorp install"}).(worktreeSetup).line(); !strings.HasPrefix(line, "[harness] ") {
		t.Errorf("line() = %q", line)
	}
}
