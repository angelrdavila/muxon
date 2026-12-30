package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

// addProjects puts projects in the sidebar, the first one on top, without opening them.
func (w *testWindow) addProjects(folders ...string) {
	w.t.Helper()
	for _, folder := range slices.Backward(folders) {
		if err := recent.Add(folder); err != nil {
			w.t.Fatal(err)
		}
	}
	w.projects.refresh()
}

func TestCollapseAProject(t *testing.T) {
	w := openProjects(t, Options{})
	first, second := trustedFolder(t), trustedFolder(t)
	saveSession(t, first, "1", "One")
	saveSession(t, second, "2", "Two")
	w.addProjects(first, second)
	w.lists("0: One 1: Two")
	if text := w.text(); !strings.Contains(text, "Hide the sessions of "+first+", now expanded") {
		t.Errorf("the window shows:\n%s", text)
	}

	w.click("collapse-0")
	w.lists("0: ▸ 1: Two")
	if text := w.text(); strings.Contains(text, "One") || !strings.Contains(text, "Show the sessions of "+first+", now collapsed") {
		t.Errorf("the window shows:\n%s", text)
	}
	w.wait("list without the collapsed project", func() bool { _, read := w.projects.saved[first]; return !read })

	again := open(t, Options{})
	again.lists("0: ▸ 1: Two")
	saveSession(t, first, "3", "Three")
	again.click("collapse-0")
	again.lists("0: Three One 1: Two")
	last := open(t, Options{})
	last.lists("0: Three One 1: Two")
	if len(w.problems())+len(again.problems()) > 0 {
		t.Errorf("errors: %v %v", w.problems(), again.problems())
	}
}

func TestCollapseByKeyboard(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "1", "One")
	w.addProjects(folder)
	w.lists("0: One")
	for range 20 {
		if w.ui.Focused() == "collapse-0" {
			break
		}
		w.ui.KeyDown(fluidui.KeyTab, false)
	}
	for _, step := range []struct {
		key  fluidui.Key
		want string
	}{{fluidui.KeyEnter, "0: ▸"}, {fluidui.KeySpace, "0: One"}} {
		w.ui.KeyDown(step.key, false)
		w.ui.KeyUp(step.key, false)
		w.lists(step.want)
		if focus := w.ui.Focused(); focus != "collapse-0" {
			t.Fatalf("after %v the focus is on %q", step.key, focus)
		}
	}
}

func TestOpeningExpandsTheProject(t *testing.T) {
	link := func(t *testing.T, folder string) string {
		t.Helper()
		link := filepath.Join(t.TempDir(), "link")
		if err := os.Symlink(folder, link); err != nil {
			t.Skipf("symlinks unavailable: %v", err)
		}
		trust(t, link)
		return link
	}
	tests := []struct {
		name string
		// here is set when a session of the project is already open.
		here bool
		do   func(t *testing.T, w *testWindow, folder string)
		want string
	}{
		{"its name", false, func(_ *testing.T, w *testWindow, _ string) { w.click("project-1") }, "0: *" + state.Untitled + " One 1: Two"},
		{"a new session", false, func(_ *testing.T, w *testWindow, _ string) { w.click("new-session-1") }, "0: *" + state.Untitled + " One 1: Two"},
		{"a saved session", false, func(_ *testing.T, w *testWindow, folder string) { w.openSaved(folder, "1") }, "0: *One 1: Two"},
		{"its folder", false, func(t *testing.T, w *testWindow, folder string) {
			if err := w.dropped([]string{folder}); err != nil {
				t.Fatal(err)
			}
		}, "0: *" + state.Untitled + " One 1: Two"},
		{"a link to its folder", false, func(t *testing.T, w *testWindow, folder string) { w.openProject(link(t, folder)) }, "0: *" + state.Untitled + " One 1: Two"},
		{"its name again", true, func(_ *testing.T, w *testWindow, _ string) { w.click("project-0") }, "0: *One 1: Two"},
		{"a new session after another one", true, func(_ *testing.T, w *testWindow, _ string) { w.click("new-session-0") }, "0: *" + state.Untitled + " One 1: Two"},
		{"the open session", true, func(_ *testing.T, w *testWindow, folder string) { w.openSaved(folder, "1") }, "0: *One 1: Two"},
		{"a link to its folder again", true, func(t *testing.T, w *testWindow, folder string) { w.openProject(link(t, folder)) }, "0: *One 1: Two"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			w := openProjects(t, Options{})
			folder, other := trustedFolder(t), trustedFolder(t)
			saveSession(t, folder, "1", "One")
			saveSession(t, other, "2", "Two")
			w.addProjects(other, folder)
			w.lists("0: Two 1: One")
			if tt.here {
				w.openSaved(folder, "1")
				w.lists("0: *One 1: Two")
				w.click("collapse-0")
				w.lists("0: ▸* 1: Two")
			} else {
				w.click("collapse-1")
				w.lists("0: Two 1: ▸")
			}
			tt.do(t, w, folder)
			w.lists(tt.want)
			if focus := w.ui.Focused(); focus != "prompt::input" || len(w.problems()) > 0 {
				t.Errorf("the focus is on %q, errors %v", focus, w.problems())
			}
			if collapsed, err := recent.Collapsed(); err != nil || len(collapsed) > 0 {
				t.Errorf("still collapsed: %v, %v", collapsed, err)
			}
		})
	}
}

func TestCollapsedProjectWithTheOpenSession(t *testing.T) {
	w := openProjects(t, Options{})
	folder, other := trustedFolder(t), trustedFolder(t)
	saveSession(t, other, "2", "Two")
	w.addProjects(folder, other)
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " 1: Two")
	const marked = ", which has the open session"
	if strings.Contains(w.text(), marked) {
		t.Errorf("an expanded project is marked:\n%s", w.text())
	}
	w.click("collapse-0")
	w.click("collapse-1")
	w.lists("0: ▸* 1: ▸")
	if text := w.text(); !strings.Contains(text, "Open "+folder+marked) || strings.Contains(text, "Open "+other+marked) {
		t.Errorf("the window shows:\n%s", text)
	}

	w.submit("Three")
	w.wait("answer", func() bool { return !w.chat.session.Running() && strings.Contains(w.text(), "You: Three") })
	w.lists("0: ▸* 1: ▸")
	w.openProject(folder)
	if !w.projects.reveal {
		t.Error("the list does not scroll to the open session")
	}
	w.lists("0: *Three 1: ▸")
}

func TestCollapseAProjectWithArchivedSessions(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("1")
	w.act(0, "1", "Archive")
	w.lists("0: *" + state.Untitled + " [1 ]")
	w.click("archive-0")
	w.click(sessionRowIDWhenListed(w, 0, "1"))
	w.lists("0: [1 *1 ]")
	if w.shows("No sessions yet")() {
		t.Errorf("a project whose sessions are archived shows:\n%s", w.text())
	}

	w.click("collapse-0")
	w.lists("0: ▸*")
	if w.shows("Archived (1)")() || !w.shows(archivedNote)() {
		t.Errorf("after collapsing, the window shows:\n%s", w.text())
	}
	w.click("restore")
	w.wait("end of the note", func() bool { return !w.shows(archivedNote)() })
	w.lists("0: ▸*")
	w.click("collapse-0")
	w.lists("0: *1")
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestOpenACollapsedProjectWhileAGoalRuns(t *testing.T) {
	w := openProjects(t, Options{})
	folder, other := trustedFolder(t), trustedFolder(t)
	saveSession(t, other, "2", "Two")
	w.addProjects(folder, other)
	w.openProject(folder)
	w.lists("0: *" + state.Untitled + " 1: Two")
	w.click("collapse-1")
	running := w.runForever()
	w.lists("0: *Think forever 1: ▸")
	w.click("project-1")
	w.lists("0: *" + state.Untitled + " Two 1: Think forever")
	if !running.Running() {
		t.Error("the goal was stopped")
	}
	w.click("collapse-1")
	w.lists("0: *" + state.Untitled + " Two 1: ▸")
	if text := w.text(); !strings.Contains(text, "where a session is working") {
		t.Errorf("the collapsed project does not say that a session works:\n%s", text)
	}
}

func TestCollapseKeepsShowMore(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	var all []string
	for _, title := range []string{"A", "B", "C", "D", "E", "F", "G"} {
		saveSession(t, folder, title, title)
		all = append([]string{title}, all...)
	}
	w.addProjects(folder)
	w.lists("0: " + strings.Join(all[:fewSessions], " ") + " …")
	w.click("more-sessions-0")
	w.lists("0: " + strings.Join(all, " "))
	w.click("collapse-0")
	w.lists("0: ▸")
	w.click("collapse-0")
	w.lists("0: " + strings.Join(all, " "))
}

func TestRemoveACollapsedProject(t *testing.T) {
	w := openProjects(t, Options{})
	folder, other := trustedFolder(t), trustedFolder(t)
	saveSession(t, folder, "1", "One")
	saveSession(t, other, "2", "Two")
	w.addProjects(folder, other)
	w.lists("0: One 1: Two")
	w.click("collapse-0")
	w.click("collapse-1")
	w.lists("0: ▸ 1: ▸")
	w.click("forget-0")
	w.lists("0: ▸")
	if collapsed, err := recent.Collapsed(); err != nil || !slices.Equal(collapsed, []string{other}) {
		t.Errorf("collapsed: %v, %v", collapsed, err)
	}
	w.addProjects(folder)
	w.lists("0: One 1: ▸")
}

func TestExpandSaysWhatIsMissing(t *testing.T) {
	const reading, none = "Reading the sessions…", "No sessions yet"
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	saveSession(t, folder, "1", "One")
	w.addProjects(folder)
	w.lists("0: One")
	w.click("collapse-0")
	w.lists("0: ▸")
	w.wait("end of the reading", func() bool { return !w.projects.reading })
	if text := w.text(); strings.Contains(text, reading) || strings.Contains(text, none) {
		t.Errorf("a collapsed project shows:\n%s", text)
	}

	if err := recent.SetCollapsed(folder, false); err != nil {
		t.Fatal(err)
	}
	w.projects.refresh()
	if err := w.ui.Layout(screen); err != nil {
		t.Fatal(err)
	}
	if text := w.text(); !strings.Contains(text, reading) {
		t.Errorf("before the sessions are read, the window shows:\n%s", text)
	}
	w.lists("0: One")
	if text := w.text(); strings.Contains(text, reading) || strings.Contains(text, none) {
		t.Errorf("after the sessions are read, the window shows:\n%s", text)
	}

	w.addProjects(trustedFolder(t))
	w.lists("0: 1: One")
	if text := w.text(); strings.Count(text, none) != 1 {
		t.Errorf("with a project without sessions, the window shows:\n%s", text)
	}
}

func TestExpandWhenTheSessionsCannotBeRead(t *testing.T) {
	w := openProjects(t, Options{})
	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "muxon.sqlite"), []byte("not a database, but long enough to look like one"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder := trustedFolder(t)
	w.addProjects(folder)
	w.click("collapse-0")
	w.click("collapse-0")
	w.wait("problem", func() bool { return !w.projects.reading && w.projects.problem != "" })
	if !w.shows("The saved sessions")() {
		t.Error("the window does not say that the sessions can't be read")
	}
	if text := w.text(); strings.Contains(text, "Reading the sessions") || strings.Contains(text, "No sessions yet") {
		t.Errorf("the window shows:\n%s", text)
	}
}
