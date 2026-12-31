package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

// openRepository opens a new project that is a git repository.
func (w *testWindow) openRepository() string {
	w.t.Helper()
	folder := trustedFolder(w.t)
	write(w.t, folder, ".gitignore", ".muxon/\n")
	write(w.t, folder, "a.zz", "one\n")
	repository(w.t, folder)
	w.openProject(folder)
	w.wait("project", func() bool { return w.chat != nil && w.chat.session.Workspace() == folder })
	return folder
}

// inWorktree waits until the window shows a session in a worktree of folder.
func (w *testWindow) inWorktree(folder string) *app.Worktree {
	w.t.Helper()
	w.wait("worktree", func() bool { return w.chat.session.Worktree() != nil })
	at := w.chat.session.Worktree()
	if w.chat.session.Project() != folder || at.Project != folder || at.Folder == folder {
		w.t.Errorf("the session works in %+v, not in a worktree of %s", at, folder)
	}
	return at
}

func content(t *testing.T, folder, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(folder, name))
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return strings.ReplaceAll(string(text), "\r\n", "\n")
}

func TestABusyFolderOffersAWorktree(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	first := w.runForever()
	w.lists("0: *Think forever")
	write(t, folder, "a.zz", "changed\n")
	w.newSession(folder)
	w.lists("0: *" + state.Untitled + " Think forever")
	refused := w.chat.session
	w.chat.attachments.add([]string{savePNG(t, "zorp.png")})
	w.wait("picture", func() bool { return len(w.chat.attachments.items) == 1 })

	w.submit("Fix the test")
	w.wait("offer", w.shows("Another session works here"))
	if text := w.text(); !strings.Contains(text, "“Think forever”") || w.ui.Focused() != "ask-0" {
		t.Errorf("the focus is on %s, and the window shows\n%s", w.ui.Focused(), text)
	}
	w.click("ask-0")
	w.layout()
	if w.chat.session != refused || w.chat.prompt.Value() != "Fix the test" || len(w.chat.attachments.items) != 1 {
		t.Fatalf("after a no, the prompt box has %q and %d pictures", w.chat.prompt.Value(), len(w.chat.attachments.items))
	}

	w.submit("Fix the test")
	w.wait("offer", w.shows("Another session works here"))
	w.click("ask-2")
	at := w.inWorktree(folder)
	w.wait("goal in the worktree", func() bool { return w.chat.session.Title() == "Fix the test" })
	if !first.Running() || w.chat.prompt.Value() != "" || content(t, at.Folder, "a.zz") != "changed\n" {
		t.Errorf("the first goal runs: %t, the prompt box has %q, a.zz is %q", first.Running(), w.chat.prompt.Value(), content(t, at.Folder, "a.zz"))
	}
	w.wait("branch", w.shows(at.Branch))
	w.wait("picture of the goal", w.shows("zorp.png"))
	if left := len(w.chat.attachments.items); left != 0 {
		t.Errorf("%d pictures are still in the prompt box", left)
	}
	w.lists("0: *Fix the test Think forever")
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() })
	if folders, err := recent.Projects(); err != nil || len(folders) != 1 {
		t.Errorf("projects = %q, %v", folders, err)
	}
	w.noProblems()
}

func TestABusyFolderWithoutGit(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith()
	folder := w.chat.session.Workspace()
	w.runForever()
	w.newSession(folder)
	w.lists("0: *" + state.Untitled + " Think forever")
	w.submit("Fix the test")
	w.wait("refusal", func() bool { return len(w.problems()) == 1 })
	if got := w.problems()[0]; strings.Contains(got, "worktree") || w.asking != 0 || w.chat.prompt.Value() != "Fix the test" {
		t.Errorf("the user reads %q, and the prompt box has %q", got, w.chat.prompt.Value())
	}
}

func TestWorktreeFromTheMenu(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	write(t, folder, "a.zz", "changed\n")
	menu := func() {
		w.click("project-menu-0")
		w.choose("New session in a worktree…")
		w.wait("question", w.shows("From the last commit"))
	}
	menu()
	w.click("ask-1")
	at := w.inWorktree(folder)
	id := w.chat.session.ID()
	if got := content(t, at.Folder, "a.zz"); got != "one\n" {
		t.Errorf("a.zz = %q", got)
	}
	w.lists("0: *" + state.Untitled)
	w.act(0, id, "Copy the branch name")
	if w.clipboard.text != at.Branch {
		t.Errorf("copied %q", w.clipboard.text)
	}
	w.use(scripted.New([]provider.Response{{Text: "Done."}}))
	w.submit("Paint it red")
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() != "" })
	w.lists("0: *Paint it red")

	w.newSession(folder)
	w.lists("0: *" + state.Untitled + " Paint it red")
	if w.chat.session.Workspace() != folder {
		t.Errorf("a plain new session is in %s", w.chat.session.Workspace())
	}
	w.wait("row", w.shows("Open the session: Paint it red, in a worktree on the branch "+at.Branch))
	w.click(sessionRowID(0, id))
	w.lists("0: *Paint it red")
	if again := w.inWorktree(folder); again.Branch != at.Branch || !w.chat.session.Trusted() {
		t.Errorf("the session opens in %+v", again)
	}

	if text := strings.ReplaceAll(w.asks(0, id, "Delete…", deleteQuestion), "\n", ""); !strings.Contains(text, at.Branch) || !strings.Contains(text, "Its worktree stays") {
		t.Errorf("the question is\n%s", text)
	}
	w.click("ask-1")
	w.lists("0: *" + state.Untitled)
	if content(t, at.Folder, "a.zz") == "" {
		t.Error("the worktree is gone")
	}

	menu()
	w.click("ask-2")
	unused := w.inWorktree(folder)
	w.newSession(folder)
	w.wait("session in the project", func() bool { return w.chat.session.Worktree() == nil })
	w.wait("end of the unused worktree", func() bool { return !exists(t, unused.Folder) })
	w.noProblems()
}

func TestNewSessionInTheFolderOrAWorktree(t *testing.T) {
	const inFolder, inWorktree = "In the project folder", "In a new worktree…"
	w := openProjects(t, Options{})
	folder := w.openRepository()
	w.lists("0: *" + state.Untitled)
	first := w.chat.session

	w.click("new-session-0")
	var entries []string
	for _, entry := range w.menu() {
		entries = append(entries, entry.Name)
	}
	if want := []string{inFolder, inWorktree}; !slices.Equal(entries, want) || w.chat.session != first {
		t.Fatalf("the menu has %q, want %q", entries, want)
	}
	w.choose(inFolder)
	if w.chat.session != first || w.ui.Focused() != "prompt::input" {
		t.Errorf("a session without a goal was replaced: %t; the focus is on %q", w.chat.session != first, w.ui.Focused())
	}

	w.submit("Paint it red")
	w.wait("end of the goal", func() bool { return !first.Running() })
	w.lists("0: *Paint it red")
	w.click("new-session-0")
	w.choose(inFolder)
	w.lists("0: *" + state.Untitled + " Paint it red")
	if w.chat.session.Workspace() != folder {
		t.Errorf("the new session is in %s", w.chat.session.Workspace())
	}

	w.click("new-session-0")
	w.choose(inWorktree)
	w.wait("question", w.shows("From the last commit"))
	w.click("ask-1")
	w.inWorktree(folder)
	w.noProblems()
}

// Without git there is nothing to choose, until the project gets a repository.
func TestNewSessionWithoutGit(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("One")
	w.openSaved(folder, "One")
	w.lists("0: *One")
	w.click("new-session-0")
	w.lists("0: *" + state.Untitled + " One")
	if len(w.menu()) != 0 {
		t.Errorf("a menu is open: %+v", w.menu())
	}

	write(t, folder, "a.zz", "one\n")
	repository(t, folder)
	w.projects.refresh()
	w.layout()
	w.click("new-session-0")
	w.choose("In a new worktree…")
	w.wait("question", w.shows("From the last commit"))
	w.noProblems()
}

func TestWorktreeOfAProjectThatIsNotTrusted(t *testing.T) {
	w := openProjects(t, Options{})
	folder := t.TempDir()
	write(t, folder, "a.zz", "one\n")
	repository(t, folder)
	w.openProject(folder)
	w.wait("question", w.shows("Trust this workspace?"))
	w.click("ask-0")
	w.layout()
	w.askWorktree(folder)
	w.wait("question", w.shows("From the last commit"))
	w.click("ask-1")
	w.wait("question about the project", w.shows("Trust this workspace?"))
	w.click("ask-1")
	w.inWorktree(folder)
	if !w.chat.session.Trusted() || w.asking != 0 {
		t.Error("the user is asked again in the worktree")
	}
	w.noProblems()
}

func TestWorktreeThatCannotBeMade(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith()
	before := w.chat.session
	w.askWorktree(folder)
	w.wait("question", w.shows("From the last commit"))
	w.click("ask-1")
	w.wait("problem", func() bool { return len(w.problems()) == 1 })
	w.wait("list", func() bool { return !w.shows("Making a worktree")() })
	if w.chat.session != before || !strings.Contains(w.problems()[0], "worktree") {
		t.Errorf("the user reads %q", w.problems())
	}
}
