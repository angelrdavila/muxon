package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// saveSession stores a session with a goal and its answer, as the CLI does, but without
// a folder in the project.
func saveSession(t *testing.T, folder, id, goal string) {
	t.Helper()
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	chat, err := database.StartChat(db.Chat{SessionID: id, Workspace: folder})
	if err != nil {
		t.Fatal(err)
	}
	if err := database.AppendMessages(chat, []db.Message{{Role: "user", Content: goal}, {Role: "assistant", Content: "Answer to " + goal}}); err != nil {
		t.Fatal(err)
	}
	if err := database.FinishChat(chat, db.Summary{Outcome: "done"}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(time.Millisecond)
}

// trustedFolder is a project that muxon may work in.
func trustedFolder(t *testing.T) string {
	t.Helper()
	folder := t.TempDir()
	trust(t, folder)
	return folder
}

func trust(t *testing.T, folder string) {
	t.Helper()
	if err := security.UpdateTrust(func(s *security.TrustStore) { s.AddRoot(folder) }); err != nil {
		t.Fatal(err)
	}
}

// listed is what the sidebar shows: each project as its number, its sessions, and in
// brackets how many are archived and those that are listed. The open one has a star, and
// so has the arrow of a collapsed project that hides it.
func (w *testWindow) listed() string {
	var out []string
	for i, project := range w.projects.shown.projects {
		out = append(out, fmt.Sprintf("%d:", i))
		switch {
		case project.HidesOpen:
			out = append(out, "▸*")
		case project.Collapsed:
			out = append(out, "▸")
		case project.Unread:
			out = append(out, "?")
		}
		add := func(sessions []state.Session, more bool) {
			for _, session := range sessions {
				title := session.Title
				if session.Open {
					title = "*" + title
				}
				out = append(out, title)
			}
			if more {
				out = append(out, "…")
			}
		}
		add(project.Sessions, project.More)
		if archive := project.Archive; archive.Count > 0 {
			out = append(out, fmt.Sprintf("[%d", archive.Count))
			add(archive.Sessions, archive.More)
			out = append(out, "]")
		}
	}
	return strings.Join(out, " ")
}

// settled waits until nobody looks at the folders or reads the sessions for the list.
func (w *testWindow) settled() {
	w.t.Helper()
	w.wait("end of the work on the list", func() bool { return !w.projects.reading && len(w.projects.looking) == 0 })
}

func (w *testWindow) lists(want string) {
	w.t.Helper()
	w.wait(fmt.Sprintf("list %q instead of %q", want, w.listed()), func() bool { return w.listed() == want })
}

func TestSessionsOfEachProject(t *testing.T) {
	w := openProjects(t, Options{})
	first, second := trustedFolder(t), trustedFolder(t)
	saveSession(t, first, "1", "One")
	saveSession(t, second, "1", "Elsewhere")
	saveSession(t, first, "2", "Two")
	for _, folder := range []string{first, second} {
		if err := recent.Add(folder); err != nil {
			t.Fatal(err)
		}
	}
	w.projects.refresh()
	w.lists("0: Two One 1: Elsewhere")

	w.click(sessionRowID(0, "1"))
	w.lists("0: Two *One 1: Elsewhere")
	if text := w.text(); !strings.Contains(text, "Answer to One") || !strings.Contains(text, "The open session: One") || !strings.Contains(text, "Open the session: Two") {
		t.Errorf("the window shows:\n%s", text)
	}
	if focus := w.ui.Focused(); focus != "prompt::input" {
		t.Errorf("the focus is on %q", focus)
	}

	open := w.chat.session
	w.settings.show()
	w.layout()
	w.click(sessionRowID(0, "1"))
	if w.chat.session != open || w.settings.open.Get() {
		t.Errorf("the open session was opened again: %t; the settings are open: %t", w.chat.session != open, w.settings.open.Get())
	}

	w.submit("Go on")
	w.wait("answer", func() bool { return !w.chat.session.Running() && strings.Contains(w.text(), "You: Go on") })
	w.lists("0: *One Two 1: Elsewhere")
	if history := w.chat.session.History(); history[0].Content != "One" {
		t.Errorf("the goal ran without the old conversation: %+v", history)
	}

	w.click(sessionRowID(1, "1"))
	w.lists("0: One Two 1: *Elsewhere")
	if got := w.chat.session.Workspace(); got != second || len(w.problems()) > 0 {
		t.Errorf("opened %s, errors %v", got, w.problems())
	}
}

func TestNewSessionInAnOpenProject(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "1", "One")
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " One")
	first := w.chat.session
	w.click("new-session-0")
	if w.chat.session != first {
		t.Error("a session without a goal was replaced by another one")
	}

	w.submit("Two\nwith more")
	w.lists("0: *Two One")
	w.wait("answer", func() bool { return !first.Running() })
	w.click("new-session-0")
	w.lists("0: *" + state.Untitled + " Two One")
	if w.chat.session == first || w.chat.session.Workspace() != folder {
		t.Errorf("the new session is in %s", w.chat.session.Workspace())
	}

	w.click(sessionRowID(0, first.ID()))
	w.lists("0: *Two One")
	if text := w.text(); !strings.Contains(text, "You: Two") || len(w.problems()) > 0 {
		t.Errorf("errors %v; the window shows:\n%s", w.problems(), text)
	}
}

func TestSessionThroughALink(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	trust(t, link)
	saveSession(t, folder, "1", "One")
	w.openProject(link)
	w.lists("0: *" + state.Untitled + " One")
	w.click(sessionRowID(0, "1"))
	w.lists("0: *One")
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestSessionThatCannotBeOpened(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "future", "From a newer muxon")
	trace := filepath.Join(folder, ".muxon", "sessions", "future")
	if err := os.MkdirAll(trace, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(trace, "trace.jsonl"), []byte(`{"type":"session.start","schema_version":"9.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " From a newer muxon")
	open := w.chat.session
	w.click(sessionRowID(0, "future"))
	w.wait("error", func() bool { return len(w.problems()) == 1 })
	if !strings.Contains(w.problems()[0], "newer muxon") || w.chat.session != open {
		t.Errorf("errors %v, still in the same session: %t", w.problems(), w.chat.session == open)
	}
	w.lists("0: *" + state.Untitled + " From a newer muxon")
}

func TestShowMoreSessions(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	const total = fewSessions + 2
	var all []string
	for i := range total {
		title := fmt.Sprint("S", i)
		saveSession(t, folder, title, title)
		all = append([]string{title}, all...)
	}
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " " + strings.Join(all[:fewSessions], " ") + " …")
	w.click("more-sessions-0")
	w.lists("0: *" + state.Untitled + " " + strings.Join(all, " "))

	w.click(sessionRowID(0, "S0"))
	w.lists("0: " + strings.Join(all[:total-1], " ") + " *S0")
	delete(w.projects.limits, folder)
	w.projects.refresh()
	w.lists("0: " + strings.Join(all[:fewSessions-1], " ") + " *S0 …")
}

func TestSessionsThatCannotBeRead(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "1", "One")
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " One")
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
	saved, err := os.ReadFile(database)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(database, []byte("not a database, but long enough to look like one"), 0o600); err != nil {
		t.Fatal(err)
	}
	w.projects.refresh()
	w.wait("problem", w.shows("The saved sessions"))
	if got := w.listed(); got != "0: *"+state.Untitled+" One" {
		t.Errorf("the list has %q", got)
	}
	if err := os.WriteFile(database, saved, 0o600); err != nil {
		t.Fatal(err)
	}
	w.projects.refresh()
	w.wait("list without a problem", func() bool { return !w.shows("The saved sessions")() })
}

// runForever makes the open session work until it is stopped.
func (w *testWindow) runForever(says ...string) *app.Session {
	w.t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		w.t.Fatal(err)
	}
	session := w.chat.session
	model := begun{endless{scripted.New(nil)}, strings.Join(says, " "), make(chan struct{}), new(sync.Once)}
	session.SetConnection(app.Connection{Provider: model, Manifest: manifest})
	w.submit("Think forever")
	w.wait("call of the model", func() bool {
		select {
		case <-model.called:
			return session.Running()
		default:
			return false
		}
	})
	w.find(target{folder: session.Project(), session: session.ID()}).draw()
	return session
}

func TestTheLastChoiceWins(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "slow", "Slow")
	saveSession(t, folder, "fast", "Fast")
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " Fast Slow")
	open, release := w.openSession, make(chan struct{})
	opened := make(chan *app.Session, 1)
	w.openSession = func(opt app.OpenOptions) (*app.Session, app.Start, error) {
		if opt.ID != "slow" {
			return open(opt)
		}
		<-release
		session, start, err := open(opt)
		opened <- session
		return session, start, err
	}
	w.click(sessionRowID(0, "slow"))
	w.click(sessionRowID(0, "fast"))
	w.lists("0: *Fast Slow")
	close(release)
	late := <-opened
	w.wait("end of the session that is not wanted any more", func() bool { return late.Send("x") == app.ErrClosed })
	w.lists("0: *Fast Slow")
}

func TestSessionsKeepTheConnection(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "1", "One")
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " One")
	present := scripted.New([]provider.Response{})
	w.chat.session.SetConnection(app.Connection{Provider: present, ProviderID: "zorp"})
	var got app.Connection
	open := w.openSession
	w.openSession = func(opt app.OpenOptions) (*app.Session, app.Start, error) {
		got = opt.Connection
		return open(opt)
	}
	w.click(sessionRowID(0, "1"))
	w.lists("0: *One")
	if got.Provider != provider.Provider(present) || got.ProviderID != "zorp" {
		t.Errorf("the next session was offered %+v", got)
	}
}

func TestTheListKeepsTheFocus(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "1", "One")
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " One")
	row := sessionRowID(0, "1")
	if err := w.ui.Focus(row); err != nil {
		t.Fatal(err)
	}
	saveSession(t, folder, "2", "Two")
	w.projects.refresh()
	w.lists("0: *" + state.Untitled + " Two One")
	if got := w.ui.Focused(); got != row {
		t.Errorf("the focus is on %q", got)
	}
}

func TestTheListKeepsAMenuOpen(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	saveSession(t, folder, "1", "One")
	w.projects.refresh()
	w.lists("0: *" + state.Untitled + " One")
	area := "session-area-0-1"
	for i, open := range map[string]func() error{
		"project-menu-0":      func() error { return w.ui.OpenMenu("project-menu-0") },
		sessionMenuID(0, "1"): func() error { return w.ui.OpenMenu(sessionMenuID(0, "1")) },
		area:                  func() error { return w.ui.OpenContextMenu(area, 10, 10) },
	} {
		t.Run(i, func(t *testing.T) {
			before := w.listed()
			if err := open(); err != nil {
				t.Fatal(err)
			}
			w.layout()
			saveSession(t, folder, "new "+i, "New "+i)
			w.projects.refresh()
			w.wait("sessions", func() bool { return !w.projects.reading })
			if !w.ui.SelectOpen(i) || w.listed() != before {
				t.Errorf("the menu is open: %t; the list has %s", w.ui.SelectOpen(i), w.listed())
			}
			w.ui.CloseSelect()
			w.wait("new session", w.shows("New "+i))
		})
	}
}

// The hint of a row is to its right, past its last button, whatever the row has.
func TestHintsAreBesideTheRow(t *testing.T) {
	w := openProjects(t, Options{})
	project := state.Project{Folder: "p"}
	w.projects.shown.repositories = []string{"r"}
	const width = 300.0
	for name, row := range map[string]struct {
		element  fluidui.Element
		triggers []string
	}{
		"project":  {w.projects.projectRow(0, "p", project), []string{"new-session-0", "project-menu-0"}},
		"git":      {w.projects.projectRow(0, "r", state.Project{Folder: "r"}), []string{"new-session-0", "project-menu-0"}},
		"saved":    {w.projects.sessionRow(0, project, state.Session{ID: "1", Title: "one", Active: time.Now()}), []string{sessionRowID(0, "1"), sessionMenuID(0, "1")}},
		"active":   {w.projects.sessionRow(0, project, state.Session{ID: "1", Title: "one", Active: time.Now(), Activity: state.Works}), []string{sessionRowID(0, "1"), sessionMenuID(0, "1")}},
		"archived": {w.projects.sessionRow(0, project, state.Session{ID: "1", Title: "one", Active: time.Now(), Archived: true}), []string{sessionRowID(0, "1"), sessionMenuID(0, "1")}},
		"unsaved":  {w.projects.sessionRow(0, project, state.Session{ID: "1", Title: "one"}), []string{sessionRowID(0, "1")}},
	} {
		t.Run(name, func(t *testing.T) {
			ui := fluidui.NewUI()
			if err := ui.AddTree(fluidui.FlexColumn(row.element).Width(fluidui.Px(width))); err != nil {
				t.Fatal(err)
			}
			ui.Flush()
			if err := ui.Layout(fluidui.Rect{W: 1000, H: 400}); err != nil {
				t.Fatal(err)
			}
			for _, id := range row.triggers {
				widget, _ := ui.Lookup(id)
				at, ok := ui.Bounds(id)
				if !ok || widget.Tooltip == "" || widget.TooltipOptions == nil {
					t.Fatalf("%s has no placed hint", id)
				}
				hint := widget.TooltipOptions
				if start := at.X + at.W + hint.SideOffset; hint.Side != fluidui.TooltipRight || start < width-0.5 || start > width+0.5 {
					t.Errorf("the hint of %s is at %q from %v, and the row ends at %v", id, hint.Side, start, width)
				}
				if !hint.DisableHoverableContent {
					t.Errorf("the hint of %s holds the pointer", id)
				}
			}
		})
	}
}
