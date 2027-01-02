package ui

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

const archivedNote = "This session is archived"

// openWith opens a new project that has saved sessions with these titles, the oldest one
// first. The titles are also their ids.
func (w *testWindow) openWith(titles ...string) string {
	w.t.Helper()
	folder := trustedFolder(w.t)
	for _, title := range titles {
		saveSession(w.t, folder, title, title)
	}
	w.openProject(folder)
	w.wait("project", func() bool { return w.chat != nil && w.chat.session.Workspace() == folder })
	return folder
}

// menu lists the entries of the menu that is open.
func (w *testWindow) menu() []fluidui.AccessibilityNode {
	var entries []fluidui.AccessibilityNode
	for _, node := range w.ui.AccessibilityTree() {
		if node.Role == fluidui.AccessibilityMenuItem {
			entries = append(entries, node)
		}
	}
	return entries
}

// choose clicks an entry of the menu that is open.
func (w *testWindow) choose(label string) {
	w.t.Helper()
	for _, entry := range w.menu() {
		if entry.Name == label && w.ui.PerformAccessibilityAction(entry.ID, fluidui.AccessibilityActivate) {
			w.layout()
			return
		}
	}
	w.t.Fatalf("no entry %q; the menu has %+v", label, w.menu())
}

// act chooses an entry in the menu of a session. A new session has none until it is saved
// and the list was read.
func (w *testWindow) act(project int, session, label string) {
	w.t.Helper()
	menu := sessionMenuID(project, session)
	w.wait("menu of the session "+session, func() bool {
		_, ok := w.ui.Lookup(menu)
		return ok
	})
	w.click(menu)
	w.choose(label)
}

// forgets removes a project from the list with its menu.
func (w *testWindow) forgets(project int) {
	w.t.Helper()
	w.click(fmt.Sprintf("project-menu-%d", project))
	w.choose("Remove from this list")
}

func (w *testWindow) keys(keys ...fluidui.Key) {
	w.t.Helper()
	for _, key := range keys {
		if err := w.ui.KeyDownWithModifiers(key, fluidui.Modifiers{}); err != nil {
			w.t.Fatal(err)
		}
		w.layout()
	}
}

func TestArchiveAndRestore(t *testing.T) {
	w := openProjects(t, Options{})
	other := w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	folder := w.openWith("1", "2", "3")
	w.lists("0: 1 1: *" + state.Untitled + " 3 2 1")
	open := w.chat.session

	w.act(1, "1", "Archive")
	w.lists("0: 1 1: *" + state.Untitled + " 3 2 [1 ]")
	w.act(1, "3", "Archive")
	w.lists("0: 1 1: *" + state.Untitled + " 2 [2 ]")
	if w.chat.session != open || strings.Contains(w.text(), archivedNote) {
		t.Errorf("archiving another session changed the open one")
	}

	w.click("archive-1")
	w.lists("0: 1 1: *" + state.Untitled + " 2 [2 3 1 ]")
	w.act(1, "3", "Restore")
	w.lists("0: 1 1: *" + state.Untitled + " 3 2 [1 1 ]")

	w.click(sessionRowID(1, "1"))
	w.lists("0: 1 1: 3 2 [1 *1 ]")
	text := w.text()
	if !strings.Contains(text, archivedNote) || !strings.Contains(text, "The open archived session: 1") || !strings.Contains(text, "Answer to 1") {
		t.Errorf("the window shows:\n%s", text)
	}
	w.click("archive-1")
	w.lists("0: 1 1: 3 2 [1 *1 ]")
	w.click("restore")
	w.lists("0: 1 1: 3 2 *1")
	w.wait("end of the note", func() bool { return !w.shows(archivedNote)() })
	if w.chat.session.Workspace() != folder || folder == other || len(w.problems()) > 0 {
		t.Errorf("open in %s, errors %v", w.chat.session.Workspace(), w.problems())
	}
}

func TestAGoalRestoresAnArchivedSession(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1", "2")
	w.lists("0: *" + state.Untitled + " 2 1")
	w.act(0, "1", "Archive")
	w.lists("0: *" + state.Untitled + " 2 [1 ]")
	w.click("archive-0")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.wait("note", w.shows(archivedNote))
	w.submit("Go on")
	w.wait("answer", func() bool { return !w.chat.session.Running() && w.shows("You: Go on")() })
	w.lists("0: *1 2")
	if w.shows(archivedNote)() || len(w.problems()) > 0 {
		t.Errorf("errors %v; the window shows:\n%s", w.problems(), w.text())
	}
}

// sessionRowIDWhenListed waits until a session is on the screen.
func sessionRowIDWhenListed(w *testWindow, project int, session string) string {
	w.t.Helper()
	id := sessionRowID(project, session)
	w.wait("session "+session, func() bool {
		_, ok := w.ui.Lookup(id)
		return ok
	})
	return id
}

func TestArchiveTheOpenSession(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith("1", "2")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: 2 *1")
	old := w.chat.session
	w.act(0, "1", "Archive")
	w.lists("0: *" + state.Untitled + " 2 [1 ]")
	if w.chat.session == old || w.chat.session.Workspace() != folder || old.Send("x") != app.ErrClosed {
		t.Error("the archived session is still open")
	}
	if focus := w.ui.Focused(); focus != "prompt::input" || w.shows(archivedNote)() || len(w.problems()) > 0 {
		t.Errorf("the focus is on %q, errors %v; the window shows:\n%s", focus, w.problems(), w.text())
	}
	if text := w.text(); strings.Contains(text, "Actions for the session: "+state.Untitled) {
		t.Errorf("a session that is not saved has a menu:\n%s", text)
	}
}

func TestArchiveASessionThatRuns(t *testing.T) {
	const question = "Stop the running goal?"
	w := openProjects(t, Options{})
	w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	running := w.runForever()
	w.lists("0: *Think forever 1")

	w.act(0, running.ID(), "Archive")
	w.wait("question", w.shows(question))
	if text := w.text(); !strings.Contains(text, "Stop and archive") || w.ui.Focused() != "ask-0" {
		t.Errorf("the focus is on %q; the question is:\n%s", w.ui.Focused(), text)
	}
	w.click("ask-0")
	if w.chat.session != running || !running.Running() || w.listed() != "0: *Think forever 1" {
		t.Fatalf("the goal was stopped, or the session archived: %s", w.listed())
	}

	w.act(0, "1", "Archive")
	w.lists("0: *Think forever [1 ]")
	if !running.Running() || w.shows(question)() {
		t.Error("archiving another session disturbed the goal")
	}

	w.act(0, running.ID(), "Archive")
	w.wait("question", w.shows(question))
	w.click("ask-1")
	w.lists("0: *" + state.Untitled + " [2 ]")
	if running.Running() || running.LastOutcome().State != "cancelled" {
		t.Errorf("the goal ended with %+v", running.LastOutcome())
	}
	w.click("archive-0")
	w.lists("0: *" + state.Untitled + " [2 Think forever 1 ]")
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestArchiveWhenNoNewSessionCanBeOpened(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: *1")
	conn := w.chat.session.Connection()
	w.openSession = func(app.OpenOptions) (*app.Session, app.Start, error) {
		return nil, app.Start{}, errors.New("broken settings")
	}
	w.act(0, "1", "Archive")
	w.lists("0: [1 ]")
	if _, welcome := w.ui.Lookup("welcome"); w.chat != nil || !welcome || w.models.connection().Provider != conn.Provider {
		t.Errorf("a session is open: %t; the window shows:\n%s", w.chat != nil, w.text())
	}
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if got := w.problems(); !strings.Contains(got[0], "broken settings") {
		t.Errorf("errors: %v", got)
	}
}

func TestArchiveInAnUnreadableDatabase(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1")
	w.lists("0: *" + state.Untitled + " 1")
	w.settled()
	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	database := filepath.Join(home, "muxon.sqlite")
	for _, name := range []string{database + "-wal", database + "-shm"} {
		if err := os.RemoveAll(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(database, []byte("not a database, but long enough to look like one"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.act(0, "1", "Archive")
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	w.wait("problem", w.shows("The saved sessions"))
	if got := w.listed(); got != "0: *"+state.Untitled+" 1" || !strings.Contains(w.problems()[0], "Archive the session") {
		t.Errorf("the list has %q, errors %v", got, w.problems())
	}
}

func TestSessionMenuByKeyboard(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1", "2", "3")
	w.lists("0: *" + state.Untitled + " 3 2 1")
	if err := w.ui.Focus(sessionRowID(0, "3")); err != nil {
		t.Fatal(err)
	}
	w.keys(fluidui.KeyTab)
	if got := w.ui.Focused(); got != sessionMenuID(0, "3") {
		t.Fatalf("after the session, Tab goes to %q", got)
	}
	w.keys(fluidui.KeyEnter)
	if entries := w.menu(); len(entries) != 2 || entries[0].Name != "Archive" || !entries[0].Focused {
		t.Fatalf("the menu has %+v", entries)
	}
	w.keys(fluidui.KeyEscape)
	if len(w.menu()) > 0 || w.ui.Focused() != sessionMenuID(0, "3") {
		t.Errorf("after Escape the focus is on %q, the menu has %+v", w.ui.Focused(), w.menu())
	}
	w.keys(fluidui.KeyEnter, fluidui.KeyEnter)
	w.lists("0: *" + state.Untitled + " 2 1 [1 ]")
	if got := w.ui.Focused(); got != sessionMenuID(0, "2") {
		t.Errorf("after archiving, the focus is on %q", got)
	}

	if err := w.ui.Focus(sessionRowID(0, "1")); err != nil {
		t.Fatal(err)
	}
	w.keys(fluidui.KeyContextMenu)
	if entries := w.menu(); len(entries) != 2 || entries[0].Name != "Archive" || !entries[0].Focused {
		t.Fatalf("the menu key opened %+v", entries)
	}
	w.keys(fluidui.KeyEnter)
	w.lists("0: *" + state.Untitled + " 2 [2 ]")
	if got := w.ui.Focused(); got != sessionRowID(0, "2") {
		t.Errorf("after archiving the last one, the focus is on %q", got)
	}
}

func TestSessionMenuByRightClick(t *testing.T) {
	w := openProjects(t, Options{})
	w.ui.MeasureWidget = func(*fluidui.Widget) (float64, float64) { return 28, 28 }
	w.openWith("1", "2")
	w.lists("0: *" + state.Untitled + " 2 1")
	open := w.chat.session
	opens := func(id string) bool {
		t.Helper()
		row, ok := w.ui.Bounds(sessionRowID(0, id))
		if !ok {
			t.Fatalf("the session %s is not on the screen", id)
		}
		w.ui.SecondaryPointerDown(row.X+row.W/2, row.Y+row.H/2)
		w.layout()
		return w.ui.SelectOpen("session-area-0-" + id)
	}
	if opens(open.ID()) {
		t.Error("a session that is not saved has a menu")
	}
	if !opens("1") {
		t.Fatal("the right click opened no menu")
	}
	w.choose("Archive")
	w.lists("0: *" + state.Untitled + " 2 [1 ]")
	if w.chat.session != open {
		t.Error("the right click opened the session")
	}
}

func TestShowMoreArchivedSessions(t *testing.T) {
	w := openProjects(t, Options{})
	const total = fewSessions + 2
	var ids, all []string
	for i := range total {
		ids = append(ids, fmt.Sprint("S", i))
		all = append([]string{ids[i]}, all...)
	}
	folder := w.openWith(ids...)
	for _, id := range ids {
		if err := app.Archive(t.Context(), folder, id); err != nil {
			t.Fatal(err)
		}
	}
	w.projects.refresh()
	w.lists(fmt.Sprintf("0: *%s [%d ]", state.Untitled, total))
	w.click("archive-0")
	w.lists(fmt.Sprintf("0: *%s [%d %s … ]", state.Untitled, total, strings.Join(all[:fewSessions], " ")))
	w.click("more-archived-0")
	w.lists(fmt.Sprintf("0: *%s [%d %s ]", state.Untitled, total, strings.Join(all, " ")))

	w.click(sessionRowID(0, "S0"))
	w.lists(fmt.Sprintf("0: [%d %s *S0 ]", total, strings.Join(all[:total-1], " ")))
	delete(w.projects.archiveLimits, folder)
	w.projects.refresh()
	w.lists(fmt.Sprintf("0: [%d %s *S0 … ]", total, strings.Join(all[:fewSessions-1], " ")))
	w.click("archive-0")
	w.lists(fmt.Sprintf("0: [%d *S0 ]", total))
	if !w.shows(archivedNote)() {
		t.Errorf("the window shows:\n%s", w.text())
	}
}
