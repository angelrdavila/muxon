package ui

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

// changes returns the tab with the changes.
func (w *testWindow) changes() *changesTab { return w.panel.tabs[0].(*changesTab) }

// openChanges opens the panel at a view of the changes.
func (w *testWindow) openChanges(view string) {
	w.t.Helper()
	if w.panel.side == 0 {
		w.togglePanel()
	}
	w.layout()
	w.layout()
	if err := w.ui.SetTabsValue("changes-view", view); err != nil {
		w.t.Fatal(err)
	}
	w.layout()
}

// repository makes a git repository of a folder and commits what is in it.
func repository(t *testing.T, folder string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"add", "-A"}, {"commit", "-q", "-m", "x"}} {
		cmd := exec.Command("git", append([]string{"-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "-c", "core.autocrlf=false"}, args...)...)
		cmd.Dir = folder
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func write(t *testing.T, folder, name, text string) {
	t.Helper()
	path := filepath.Join(folder, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestChangesAndUndo(t *testing.T) {
	testsession.WithSnapshots(t)
	w := open(t, Options{})
	session, _ := askingSession(t, scripted.FixtureFix()...)
	w.show(session)
	w.layout()
	w.openChanges(uncommittedView)
	w.submit("Fix the failing test")
	w.wait("changes", func() bool { return !w.chat.session.Running() && len(w.changes().found.files) > 0 })
	w.wait("difference", func() bool { return w.changes().diff.ChangeCount() == 1 })
	text := w.text()
	for _, want := range []string{"1 file changed  +1 −1", "sum.go, +1 −1", "not in a git repository"} {
		if !strings.Contains(text, want) {
			t.Errorf("the changes do not show %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, uncommittedView) {
		t.Errorf("a folder without a repository has uncommitted changes:\n%s", text)
	}
	shown := make(chan string, 1)
	w.showFile = func(file string) error { shown <- file; return nil }
	w.click("changes-reveal")
	w.click("changes-next")
	if got, want := <-shown, filepath.Join(session.Workspace(), "sum.go"); got != want {
		t.Errorf("showed %s, want %s", got, want)
	}

	w.click("changes-undo")
	w.wait("undo", w.shows("Nothing changed since this session started"))
	raw, err := os.ReadFile(filepath.Join(session.Workspace(), "sum.go"))
	if err != nil || !strings.Contains(string(raw), "a - b") {
		t.Errorf("after undo: %s, %v", raw, err)
	}
	if text := w.text(); strings.Count(text, "Undid changes to sum.go") < 2 || w.changes().diff.ChangeCount() != 0 {
		t.Errorf("after undo, the chat and the panel should tell about it:\n%s", text)
	}
	w.click("changes-undo")
	w.wait("second undo", w.shows("Nothing to undo"))
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestUndoWhileAGoalRuns(t *testing.T) {
	testsession.WithSnapshots(t)
	w := open(t, Options{})
	w.show(newSession(t, endless{scripted.New(nil)}))
	w.layout()
	w.submit("think forever")
	w.wait("goal", func() bool { return w.chat.session.Running() })
	w.openChanges(sessionView)
	w.wait("undo button", func() bool { return w.changes().hasUndo.Get() })
	w.click("changes-undo")
	w.wait("refusal", w.shows("Stop the goal before you undo"))
}

func TestUncommittedChanges(t *testing.T) {
	testsession.WithSnapshots(t)
	w := open(t, Options{})
	session, _ := askingSession(t, scripted.FixtureFix()...)
	folder := session.Workspace()
	repository(t, folder)
	w.show(session)
	w.layout()
	w.openChanges(uncommittedView)
	w.wait("comparison", w.shows("Nothing changed since the last commit"))
	if w.changes().hasUndo.Get() {
		t.Error("undo is only for the changes of the session")
	}

	write(t, folder, "new/zorp\u202e.txt", "caf\xe9\n")
	w.click("changes-refresh")
	w.wait("new file", w.shows(`"zorp\u202e.txt", +1 −0 · untracked · new`))
	w.wait("text", func() bool { return w.changes().diff.ChangeCount() == 1 })
	w.submit("Fix the failing test")
	w.wait("the work of the goal", w.shows("2 files changed  +2 −1"))
	if got := w.changes().at.path; got != "new/zorp\u202e.txt" {
		t.Errorf("the refresh went to %q", got)
	}

	w.openChanges(sessionView)
	w.wait("changes of the session", func() bool { return w.changes().found.view == sessionView && w.changes().hasUndo.Get() })
	if text := w.text(); !strings.Contains(text, "1 file changed  +1 −1") || strings.Contains(text, "untracked") {
		t.Errorf("the changes of the session:\n%s", text)
	}
	w.openChanges(uncommittedView)
	w.wait("both files again", w.shows("2 files changed  +2 −1"))
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestPartOfARepository(t *testing.T) {
	top := t.TempDir()
	write(t, top, "part/a.txt", "one\n")
	write(t, top, "b.txt", "one\n")
	repository(t, top)
	write(t, top, "part/a.txt", "two\n")
	write(t, top, "b.txt", "two\n")
	w := openProjects(t, Options{Folder: filepath.Join(top, "part")})
	w.wait("question", w.shows("Trust this workspace?"))
	w.click("ask-0")
	w.openChanges(uncommittedView)
	w.wait("request for trust", w.shows("only in a folder that you trust"))
	if text := w.text(); strings.Contains(text, "a.txt") || strings.Contains(text, "file changed") {
		t.Errorf("without trust the panel shows:\n%s", text)
	}
	w.click("changes-trust")
	w.sent()
	w.click("ask-1")
	w.wait("changes", w.shows("a.txt, +1 −1"))
	text := w.text()
	for _, want := range []string{"1 file changed  +1 −1", "Only changes in part are here", filepath.Base(top)} {
		if !strings.Contains(text, want) {
			t.Errorf("the panel does not show %q:\n%s", want, text)
		}
	}
	if w.changes().needsTrust.Get() {
		t.Error("the panel still asks for trust")
	}
}

func TestBrokenRepository(t *testing.T) {
	testsession.WithSnapshots(t)
	session := newSession(t, nil)
	write(t, session.Workspace(), ".git/HEAD", "zorp")
	w := open(t, Options{})
	w.show(session)
	w.layout()
	w.openChanges(uncommittedView)
	w.wait("reason", w.shows("The project could not be compared: git"))
	w.openChanges(sessionView)
	w.wait("the other view", w.shows("Nothing changed since this session started"))
}

func TestNoGit(t *testing.T) {
	session := newSession(t, nil)
	repository(t, session.Workspace())
	t.Setenv("PATH", t.TempDir())
	w := open(t, Options{})
	w.show(session)
	w.layout()
	w.openChanges(uncommittedView)
	w.wait("reason", w.shows("did not find the git program"))
	if text := w.text(); strings.Contains(text, uncommittedView) || strings.Contains(text, "since the last commit") {
		t.Errorf("without git the panel shows:\n%s", text)
	}
}

func TestChangesFollowTheProject(t *testing.T) {
	testsession.WithSnapshots(t)
	w := open(t, Options{})
	w.openChanges(uncommittedView)
	if !w.shows("Open a project to see what changed in it")() {
		t.Errorf("without a session the panel shows:\n%s", w.text())
	}
	one, two := newSession(t, nil), newSession(t, nil)
	repository(t, one.Workspace())
	repository(t, two.Workspace())
	write(t, one.Workspace(), "one.txt", "1\n")
	write(t, two.Workspace(), "two.txt", "2\n")
	w.show(one)
	w.wait("first project", w.shows("one.txt"))
	w.openChanges(sessionView)
	w.show(two)
	w.wait("second project", w.shows("two.txt"))
	if text := w.text(); strings.Contains(text, "one.txt") || w.changes().found.view != uncommittedView {
		t.Errorf("after the second project was opened the panel shows:\n%s", text)
	}

	w.togglePanel()
	write(t, two.Workspace(), "three.txt", "3\n")
	w.layout()
	w.togglePanel()
	w.wait("file made while the panel was closed", w.shows("three.txt"))
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestParsePatch(t *testing.T) {
	t.Parallel()
	got := parsePatch("diff --git a/x b/x\nindex 1..2 100644\n--- a/x\n+++ b/x\n" +
		"@@ -9,3 +9,4 @@ func before()\n nine\r\n-ten\n+TEN\n+more\n eleven\n" +
		"@@ -40 +41 @@\n--- a dash line\n\\ No newline at end of file\n+++ plus\n\\ No newline at end of file\n")
	want := []fluidui.DiffLine{
		{Text: gapText},
		{Text: "nine\r\n", Before: 9, After: 9},
		{Kind: fluidui.DiffDelete, Text: "ten\n", Before: 10},
		{Kind: fluidui.DiffInsert, Text: "TEN\n", After: 10},
		{Kind: fluidui.DiffInsert, Text: "more\n", After: 11},
		{Text: "eleven\n", Before: 11, After: 12},
		{Text: gapText},
		{Kind: fluidui.DiffDelete, Text: "-- a dash line\n", Before: 40},
		{Kind: fluidui.DiffInsert, Text: "++ plus\n", After: 41},
	}
	if len(got.Lines) != len(want) || got.Insertions != 3 || got.Deletions != 2 {
		t.Fatalf("%d lines, +%d -%d: %+v", len(got.Lines), got.Insertions, got.Deletions, got.Lines)
	}
	for i := range want {
		if got.Lines[i] != want[i] {
			t.Errorf("line %d = %+v, want %+v", i, got.Lines[i], want[i])
		}
	}
	if got := parsePatch("@@ -0,0 +1,2 @@\n+a\n+b\n"); len(got.Lines) != 2 || got.Lines[0].After != 1 {
		t.Errorf("new file: %+v", got.Lines)
	}
	if got := parsePatch(""); len(got.Lines) != 0 {
		t.Errorf("no patch: %+v", got.Lines)
	}
}

func TestPatchNotice(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		kind  checkpoint.ChangeKind
		patch string
		err   error
		want  string
	}{
		{checkpoint.Modified, "@@", nil, ""},
		{checkpoint.Modified, "", checkpoint.ErrBinary, "not text"},
		{checkpoint.Modified, "", checkpoint.ErrTooLarge, "too large"},
		{checkpoint.Modified, "", errors.New("zorp"), "zorp"},
		{checkpoint.Renamed, "", nil, "Only the name"},
		{checkpoint.Modified, "", nil, "Only the permissions"},
		{checkpoint.Added, "", nil, "empty"},
		{checkpoint.Untracked, "", nil, "empty"},
		{checkpoint.Untracked, "", checkpoint.ErrRepository, "repository of its own"},
		{checkpoint.Conflicted, "", nil, "merge conflict"},
	} {
		got := patchNotice(checkpoint.Change{Kind: tt.kind}, tt.patch, tt.err)
		if !strings.Contains(got, tt.want) || (got == "") != (tt.want == "") {
			t.Errorf("patchNotice(%s, %q, %v) = %q, want %q", tt.kind, tt.patch, tt.err, got, tt.want)
		}
	}
}
