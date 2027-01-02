package ui

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// openWorktrees turns the panel to the list of worktrees.
func (w *testWindow) openWorktrees() *worktreesTab {
	w.t.Helper()
	at := slices.IndexFunc(w.panel.tabs, func(tab panelTab) bool { _, ok := tab.(*worktreesTab); return ok })
	tab := w.panel.tabs[at].(*worktreesTab)
	w.panel.bring(tab, true)
	w.layout()
	return tab
}

func inGit(t *testing.T, folder string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = folder
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

// knows reports whether the size of every worktree that is there is known.
func (v *worktreesTab) knows(count int) func() bool {
	return func() bool {
		return len(v.list.Worktrees) == count && !slices.ContainsFunc(v.list.Worktrees, func(w app.ProjectWorktree) bool { return !w.Gone && w.Usage == nil })
	}
}

func TestWorktreesTab(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	w.use(scripted.New([]provider.Response{{Text: "Done."}}))
	w.submit("Paint it blue")
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() != "" })
	first := w.chat.session.ID()
	foreign, gone := filepath.Join(t.TempDir(), "foreign"), filepath.Join(t.TempDir(), "gone")
	inGit(t, folder, "worktree", "add", "-q", "-b", "zorp", foreign)
	inGit(t, folder, "worktree", "add", "-q", "-b", "quux", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}
	write(t, foreign, "new.zz", strings.Repeat("x", 5000))

	tab := w.openWorktrees()
	w.wait("list", tab.knows(3))
	w.wait("the project", w.shows("· project folder · this session, Nothing uncommitted"))
	text := w.text()
	for _, want := range []string{"2 worktrees · 5", "1 with uncommitted files · 1 without a folder", "zorp, 1 uncommitted file · All commits in ", "quux, The folder is gone", "“Paint it blue”", "Commits are compared with"} {
		if !strings.Contains(text, want) {
			t.Errorf("the tab does not show %q:\n%s", want, text)
		}
	}
	if tab.here != 0 || tab.rows.Selected() != 0 || !tab.hasSession.Get() {
		t.Errorf("the open session is in %d, and %d is selected", tab.here, tab.rows.Selected())
	}

	at := slices.IndexFunc(tab.list.Worktrees, func(w app.ProjectWorktree) bool { return w.Branch == "zorp" })
	tab.rows.Select(at)
	tab.pick(at)
	w.layout()
	if want := "foreign in " + filepath.Dir(tab.list.Worktrees[at].Root); tab.folder.Get() != want {
		t.Errorf("the folder is shown as %q, want %q", tab.folder.Get(), want)
	}
	shown := make(chan string, 1)
	w.showFile = func(file string) error { shown <- file; return nil }
	w.click("worktrees-copy")
	w.click("worktrees-reveal")
	if got := <-shown; got != tab.list.Worktrees[at].Root || w.clipboard.text != got || tab.hasSession.Get() {
		t.Errorf("showed %s and copied %s", got, w.clipboard.text)
	}
	write(t, foreign, "newer.zz", "x")
	w.click("worktrees-refresh")
	w.wait("the other file", w.shows("zorp, 2 uncommitted files"))
	if tab.rows.Selected() != at {
		t.Errorf("after a refresh, %d is selected", tab.rows.Selected())
	}

	w.newInWorktree(folder)
	w.place(inWorktree)
	w.submit("Paint it red")
	made := w.inWorktree(folder)
	w.wait("the new worktree", tab.knows(4))
	w.wait("its mark", w.shows(made.Branch+" · this session"))
	main := slices.IndexFunc(tab.list.Worktrees, func(w app.ProjectWorktree) bool { return w.Main })
	tab.rows.Select(main)
	tab.pick(main)
	w.layout()
	w.click("worktrees-open")
	w.wait("the first session", func() bool { return w.chat.session.ID() == first })
	w.noProblems()
}

func TestWorktreesTabWithoutAList(t *testing.T) {
	w := openProjects(t, Options{})
	tab := w.openWorktrees()
	if !strings.Contains(w.text(), "Open a project to see its worktrees") {
		t.Errorf("without a project:\n%s", w.text())
	}
	w.openWith()
	w.openWorktrees()
	w.wait("explanation", w.shows("not in a git repository, so it has no worktrees"))
	folder := w.chat.session.Workspace()
	write(t, folder, "a.zz", "one\n")
	repository(t, folder)
	w.click("worktrees-refresh")
	w.wait("list", tab.knows(1))
	w.wait("summary", w.shows("No worktrees besides the folder of the project"))
	w.togglePanel()
	w.layout()
	if tab.onScreen {
		t.Error("the tab thinks that it is on the screen")
	}
	w.noProblems()
}

func TestWorktreesTabNeedsTrust(t *testing.T) {
	w := open(t, Options{})
	folder := t.TempDir()
	write(t, folder, "a.zz", "one\n")
	repository(t, folder)
	w.show(app.NewSession(app.SessionOptions{Workspace: folder, Version: "test"}))
	tab := w.openWorktrees()
	w.wait("refusal", w.shows("only in a folder that you trust"))
	w.click("worktrees-trust")
	w.wait("question", w.shows("Trust this workspace?"))
	w.click("ask-1")
	w.wait("list", tab.knows(1))
	if tab.needsTrust.Get() {
		t.Error("the tab still asks for trust")
	}
	w.noProblems()
}

// pressDelete clicks the button in the row of a worktree with the mouse.
func (w *testWindow) pressDelete(tab *worktreesTab, branch string) {
	w.t.Helper()
	at := slices.IndexFunc(tab.list.Worktrees, func(w app.ProjectWorktree) bool { return w.Branch == branch })
	b := deleteButton(tab.rows.RowBounds(at))
	w.ui.PointerMove(b.X+b.W/2, b.Y+b.H/2)
	w.ui.PointerDown(b.X+b.W/2, b.Y+b.H/2)
	w.ui.PointerUp(b.X+b.W/2, b.Y+b.H/2)
	w.layout()
}

func TestDeleteWorktrees(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	folders := map[string]string{}
	for _, name := range []string{"one", "two", "three", "four"} {
		folders[name] = filepath.Join(t.TempDir(), name)
		inGit(t, folder, "worktree", "add", "-q", "-b", name, folders[name])
	}
	write(t, folders["three"], "new.zz", "new\n")
	write(t, folders["four"], "new.zz", "new\n")
	tab := w.openWorktrees()
	w.wait("list", tab.knows(5))
	if tab.canDelete.Get() || !tab.canDeleteAny.Get() {
		t.Error("the project folder can be deleted, or nothing can")
	}
	w.pressDelete(tab, tab.list.Worktrees[0].Branch)
	if w.shows("Delete this worktree?")() {
		t.Error("the project folder has a button")
	}

	w.pressDelete(tab, "four")
	w.wait("question", w.shows("Delete this worktree?"))
	if text := w.text(); !strings.Contains(text, "uncommitted files, which are lost") || w.ui.Focused() != "ask-0" {
		t.Errorf("the question is\n%s", text)
	}
	w.click("ask-0")
	w.pressDelete(tab, "four")
	w.wait("question", w.shows("Delete this worktree?"))
	w.click("ask-1")
	w.wait("list without it", func() bool { return !tab.deleting && tab.knows(4)() })

	w.click("worktrees-delete-all")
	w.wait("question", w.shows("2 of 3 have nothing uncommitted"))
	w.click("ask-1")
	w.wait("list without the merged ones", func() bool { return !tab.deleting && tab.knows(2)() })
	if _, err := os.Stat(filepath.Join(folders["three"], "new.zz")); err != nil {
		t.Error(err)
	}
	w.click("worktrees-delete-all")
	w.wait("question", w.shows("Delete all (1)"))
	w.click("ask-1")
	w.wait("list without worktrees", func() bool { return !tab.deleting && tab.knows(1)() })
	if tab.canDeleteAny.Get() {
		t.Error("there is still something to delete")
	}
	w.noProblems()
}
