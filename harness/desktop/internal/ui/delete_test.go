package ui

import (
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

const (
	deleteQuestion = "Delete this session?"
	leftQuestion   = "Some of the session is left"
)

// addFiles gives a session a folder in its project, as a goal does.
func addFiles(t *testing.T, folder, id string) string {
	t.Helper()
	trace := filepath.Join(folder, ".muxon", "sessions", id)
	if err := errors.Join(os.MkdirAll(trace, 0o750), os.WriteFile(filepath.Join(trace, "trace.jsonl"), nil, 0o600)); err != nil {
		t.Fatal(err)
	}
	return trace
}

// runSQL changes the database of the test behind the back of muxon.
func runSQL(t *testing.T, statement string) {
	t.Helper()
	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	database, err := sql.Open("sqlite", filepath.Join(home, "muxon.sqlite"))
	if err != nil {
		t.Fatal(err)
	}
	database.SetMaxOpenConns(1)
	if _, err = database.Exec("PRAGMA busy_timeout = 5000"); err == nil {
		_, err = database.Exec(statement)
	}
	if err := errors.Join(err, database.Close()); err != nil {
		t.Fatal(err)
	}
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// asks chooses an entry in the menu of a session, and waits for the question.
func (w *testWindow) asks(project int, session, label, question string) string {
	w.t.Helper()
	w.act(project, session, label)
	w.wait("question", w.shows(question))
	if got := w.ui.Focused(); got != "ask-0" {
		w.t.Errorf("the focus is on %q", got)
	}
	return w.text()
}

func TestDeleteASession(t *testing.T) {
	w := openProjects(t, Options{})
	other := w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	folder := w.openWith("1", "2", "3")
	w.lists("0: 1 1: *" + state.Untitled + " 3 2 1")
	open := w.chat.session
	kept, trace, theirs := addFiles(t, folder, "2"), addFiles(t, folder, "1"), addFiles(t, other, "1")

	text := w.asks(1, "1", "Delete…", deleteQuestion)
	for _, want := range []string{"“1”", "deleted for good", "can't be undone any more", "files of the project stay", "Keep the session", "Delete"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q in the question:\n%s", want, text)
		}
	}
	if strings.Contains(text, "goal") {
		t.Errorf("the question is about a goal, but none runs:\n%s", text)
	}
	w.keys(fluidui.KeyEscape)
	w.wait("end of the question", func() bool { return !w.shows(deleteQuestion)() })
	w.asks(1, "1", "Delete…", deleteQuestion)
	w.click("ask-0")
	w.projects.refresh()
	w.wait("list", func() bool { return !w.projects.reading })
	if w.listed() != "0: 1 1: *"+state.Untitled+" 3 2 1" || !exists(t, trace) {
		t.Fatalf("the session was not kept: %s", w.listed())
	}

	w.asks(1, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: 1 1: *" + state.Untitled + " 3 2")
	if exists(t, trace) || !exists(t, kept) || !exists(t, theirs) || w.chat.session != open {
		t.Error("something else than that session was deleted, or not all of it")
	}

	w.act(1, "2", "Archive")
	w.lists("0: 1 1: *" + state.Untitled + " 3 [1 ]")
	w.click("archive-1")
	w.asks(1, "2", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: 1 1: *" + state.Untitled + " 3")
	if exists(t, kept) || !exists(t, theirs) || w.chat.session != open || len(w.problems()) > 0 {
		t.Errorf("after deleting an archived session: errors %v", w.problems())
	}
	if _, _, err := app.Open(app.OpenOptions{Workspace: folder, ID: "1"}); err == nil {
		t.Error("the deleted session can be opened")
	}
}

func TestDeleteTheOpenSession(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1", "2")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: 2 *1")
	old, trace := w.chat.session, addFiles(t, folder, "1")
	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: *" + state.Untitled + " 2")
	if w.chat.session == old || w.chat.session.Workspace() != folder || old.Send("x") != app.ErrClosed || exists(t, trace) {
		t.Error("the deleted session is still open")
	}
	if focus := w.ui.Focused(); focus != "prompt::input" || w.shows("Answer to 1")() || len(w.problems()) > 0 {
		t.Errorf("the focus is on %q, errors %v; the window shows:\n%s", focus, w.problems(), w.text())
	}
}

func TestDeleteASessionThatRuns(t *testing.T) {
	const stop = "Stop and delete"
	w := openProjects(t, Options{})
	folder := w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	running := w.runForever()
	w.lists("0: *Think forever 1")
	trace := filepath.Join(folder, ".muxon", "sessions", running.ID())

	text := w.asks(0, running.ID(), "Delete…", deleteQuestion)
	if !strings.Contains(text, "still works on a goal") || !strings.Contains(text, stop) || !strings.Contains(text, "“Think forever”") {
		t.Errorf("the question is:\n%s", text)
	}
	w.click("ask-0")
	if w.chat.session != running || !running.Running() || !exists(t, trace) {
		t.Fatal("the goal was stopped, or the session deleted")
	}

	if text := w.asks(0, "1", "Delete…", deleteQuestion); strings.Contains(text, "goal") {
		t.Errorf("the question about another session is:\n%s", text)
	}
	w.click("ask-1")
	w.lists("0: *Think forever")
	if !running.Running() || w.chat.session != running {
		t.Error("deleting another session disturbed the goal")
	}

	w.asks(0, running.ID(), "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: *" + state.Untitled)
	if running.Running() || running.LastOutcome().State != "cancelled" || exists(t, trace) || w.shows("Stop the running goal?")() {
		t.Errorf("the goal ended with %+v; its files are left: %t", running.LastOutcome(), exists(t, trace))
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestDeleteWaitsUntilTheSessionIsClosed(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	trace, closed := addFiles(t, folder, "1"), make(chan struct{})
	early := false
	w.hold(target{folder: folder, session: "1"}, func() {
		<-closed
		early = !exists(t, trace)
	})
	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.wait("end of the question", func() bool { return !w.shows(deleteQuestion)() })
	time.Sleep(50 * time.Millisecond)
	close(closed)
	w.lists("0: *" + state.Untitled)
	if early || exists(t, trace) {
		t.Errorf("deleted before the session was closed: %t; files are left: %t", early, exists(t, trace))
	}
}

func TestDeleteWhenAGoalStartsMeanwhile(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: *1")
	w.asks(0, "1", "Delete…", deleteQuestion)
	running := w.runForever()
	w.click("ask-1")
	w.wait("question about the goal", w.shows("Stop the running goal?"))
	w.click("ask-0")
	if !running.Running() || w.chat.session != running {
		t.Fatal("the goal was stopped without a question")
	}
	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: *" + state.Untitled)
	if running.Running() || len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestDeleteWhenNoNewSessionCanBeOpened(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1", "2")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: 2 *1")
	w.openSession = func(app.OpenOptions) (*app.Session, app.Start, error) {
		return nil, app.Start{}, errors.New("broken settings")
	}
	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: 2")
	if _, welcome := w.ui.Lookup("welcome"); w.chat != nil || !welcome {
		t.Errorf("a session is open: %t; the window shows:\n%s", w.chat != nil, w.text())
	}
	if got := w.problems(); len(got) != 1 || !strings.Contains(got[0], "broken settings") {
		t.Errorf("errors: %v", got)
	}
}

func TestDeleteLeavesFiles(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1", "2", "3")
	w.lists("0: *" + state.Untitled + " 3 2 1")
	sessions, outside := filepath.Join(folder, ".muxon", "sessions"), t.TempDir()
	if err := os.MkdirAll(sessions, 0o750); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"1", "2"} {
		if err := os.Symlink(outside, filepath.Join(sessions, id)); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
	}
	link := filepath.Join(sessions, "1")

	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.wait("question about the files", w.shows(leftQuestion))
	if text := w.text(); !strings.Contains(strings.ReplaceAll(text, "\n", ""), "is a link or a file") || w.ui.Focused() != "ask-0" {
		t.Errorf("the focus is on %q; the question is:\n%s", w.ui.Focused(), text)
	}
	w.click("ask-0")
	w.lists("0: *" + state.Untitled + " 3 2 " + state.Leftover)
	open := w.chat.session
	if entries := func() []fluidui.AccessibilityNode { w.click(sessionMenuID(0, "1")); return w.menu() }(); len(entries) != 1 {
		t.Errorf("the menu of what is left has %+v", entries)
	}
	w.choose("Delete the rest")
	w.wait("question about the files", w.shows(leftQuestion))
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	w.click("ask-2")
	w.lists("0: *" + state.Untitled + " 3 2")

	w.asks(0, "2", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.wait("question about the files", w.shows(leftQuestion))
	w.click("ask-0")
	w.lists("0: *" + state.Untitled + " 3 " + state.Leftover)
	w.click(sessionRowID(0, "2"))
	w.wait("question about the files", w.shows(leftQuestion))
	w.click("ask-1")
	w.lists("0: *" + state.Untitled + " 3")
	if !exists(t, filepath.Join(sessions, "2")) || !exists(t, outside) || w.chat.session != open || len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestDeleteInAProjectThatIsGone(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: *1")
	if err := os.RemoveAll(folder); err != nil {
		t.Fatal(err)
	}
	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.wait("question about the files", w.shows(leftQuestion))
	if text := strings.ReplaceAll(w.text(), "\n", ""); !strings.Contains(text, "the folder of the project can't be opened") || w.chat != nil {
		t.Errorf("a session is open: %t; the question is:\n%s", w.chat != nil, text)
	}
	w.click("ask-1")
	w.wait("list without the session", func() bool { return !strings.Contains(w.listed(), state.Leftover) && !w.projects.reading })
	if exists(t, folder) {
		t.Error("the folder of the project was made again")
	}
}

func TestDeleteWhatIsAlreadyGone(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1", "2")
	w.lists("0: *" + state.Untitled + " 2 1")
	w.asks(0, "1", "Delete…", deleteQuestion)
	if err := app.Delete(t.Context(), folder, "1"); err != nil {
		t.Fatal(err)
	}
	w.click("ask-1")
	w.lists("0: *" + state.Untitled + " 2")
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestDeleteWhenTheDatabaseFails(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	trace := addFiles(t, folder, "1")
	runSQL(t, "CREATE TRIGGER broken BEFORE DELETE ON messages BEGIN SELECT RAISE(ABORT, 'no deleting today'); END")

	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if got := w.problems()[0]; !strings.Contains(got, "Delete the session") || !strings.Contains(got, "no deleting today") {
		t.Errorf("the error is %q", got)
	}
	w.lists("0: *" + state.Untitled + " 1")
	runSQL(t, "DROP TRIGGER broken")
	w.asks(0, "1", "Delete…", deleteQuestion)
	w.click("ask-1")
	w.lists("0: *" + state.Untitled)
	if exists(t, trace) {
		t.Error("the files of the session are left")
	}
}

func TestDeleteByKeyboard(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1", "2", "3")
	w.lists("0: *" + state.Untitled + " 3 2 1")
	if err := w.ui.Focus(sessionMenuID(0, "2")); err != nil {
		t.Fatal(err)
	}
	w.keys(fluidui.KeyEnter, fluidui.KeyDown, fluidui.KeyEnter)
	w.wait("question", w.shows(deleteQuestion))
	w.keys(fluidui.KeyEnter)
	w.wait("end of the question", func() bool { return !w.shows(deleteQuestion)() })
	if got := w.ui.Focused(); got != sessionMenuID(0, "2") {
		t.Errorf("after keeping the session, the focus is on %q", got)
	}
	w.keys(fluidui.KeyEnter, fluidui.KeyDown, fluidui.KeyEnter)
	w.wait("question", w.shows(deleteQuestion))
	w.keys(fluidui.KeyTab, fluidui.KeyEnter)
	w.lists("0: *" + state.Untitled + " 3 1")
	if got := w.ui.Focused(); got != sessionMenuID(0, "1") {
		t.Errorf("after deleting, the focus is on %q", got)
	}
}
