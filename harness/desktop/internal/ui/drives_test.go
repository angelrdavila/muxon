//go:build uithread

package ui

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const outOfReach = "Can't be reached now"

// drive is a folder that stands for a drive which can stop to answer.
type drive struct {
	t    *testing.T
	root string
	// other is another path of root, by which muxon may also call it.
	other string
	// answer is closed once the drive answers. It is nil while it answers at once.
	answer chan struct{}
}

func newDrive(t *testing.T) *drive {
	t.Helper()
	d := &drive{t: t, root: filepath.Join(t.TempDir(), "drive")}
	if err := os.Mkdir(d.root, 0o700); err != nil {
		t.Fatal(err)
	}
	resolved, err := filepath.EvalSymlinks(d.root)
	if err != nil {
		t.Fatal(err)
	}
	d.other = resolved
	f := watched()
	f.mu.Lock()
	f.drives[d] = true
	f.mu.Unlock()
	t.Cleanup(func() {
		d.back()
		f.mu.Lock()
		delete(f.drives, d)
		f.mu.Unlock()
	})
	return d
}

// project makes a trusted project on the drive, with saved sessions that have these titles as ids.
func (d *drive) project(name string, sessions ...string) string {
	d.t.Helper()
	folder := filepath.Join(d.root, name)
	if err := os.Mkdir(folder, 0o700); err != nil {
		d.t.Fatal(err)
	}
	write(d.t, folder, "a.zz", "one\n")
	repository(d.t, folder)
	trust(d.t, folder)
	for _, id := range sessions {
		saveSession(d.t, folder, id, id)
	}
	return folder
}

func (d *drive) set(answer chan struct{}) {
	f := watched()
	f.mu.Lock()
	defer f.mu.Unlock()
	if d.answer != nil {
		close(d.answer)
	}
	d.answer = answer
}

// hang lets every call for the drive wait.
func (d *drive) hang() { d.set(make(chan struct{})) }

// fail ends the calls that wait with an error, and the later ones too.
func (d *drive) fail() {
	d.t.Helper()
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(10 * time.Millisecond) {
		err := os.Rename(d.root, d.root+"-away")
		if err == nil {
			break
		}
		if time.Now().After(end) {
			d.t.Fatal(err)
		}
	}
	d.set(nil)
}

// back lets the drive work again.
func (d *drive) back() {
	d.t.Helper()
	if _, err := os.Stat(d.root + "-away"); err == nil {
		if err := os.Rename(d.root+"-away", d.root); err != nil {
			d.t.Fatal(err)
		}
	}
	d.set(nil)
}

// waiting is how many calls wait for the drive.
func (d *drive) waiting() int {
	f := watched()
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.held[d]
}

// notes are what the list says of the folders of the projects.
func (w *testWindow) notes() string {
	var notes []string
	for i := range w.projects.shown.projects {
		note := ""
		if widget, ok := w.ui.Lookup(fmt.Sprintf("folder-note-%d", i)); ok {
			note = widget.Text
		}
		notes = append(notes, note)
	}
	return strings.Join(notes, "|")
}

func (w *testWindow) noted(want string) {
	w.t.Helper()
	w.wait(fmt.Sprintf("notes %q instead of %q", want, w.notes()), func() bool { return w.notes() == want })
}

// saveProjects fills the list of projects as an earlier start of the app left it, so that nobody
// has looked at the folders yet.
func saveProjects(t *testing.T, folders ...string) {
	t.Helper()
	paths := map[string]string{}
	for _, folder := range folders {
		resolved, err := filepath.EvalSymlinks(folder)
		if err != nil {
			t.Fatal(err)
		}
		if resolved != folder {
			paths[folder] = resolved
		}
	}
	content, err := json.Marshal(map[string]any{"projects": folders, "paths": paths})
	if err != nil {
		t.Fatal(err)
	}
	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "desktop.json"), content, 0o600); err != nil {
		t.Fatal(err)
	}
}

func addProjects(t *testing.T, folders ...string) {
	t.Helper()
	for _, folder := range folders {
		if err := recent.Add(folder); err != nil {
			t.Fatal(err)
		}
	}
}

func TestDriveHangsAtTheStart(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	one, two := newDrive(t), newDrive(t)
	good := trustedFolder(t)
	saveSession(t, good, "1", "Here")
	saveProjects(t, one.project("a", "A"), good, two.project("b", "B"))
	one.hang()
	two.hang()
	w := openWindow(t, NewWindow(Options{}))
	w.lists("0: ? 1: Here 2: ?")
	if text := w.text(); w.notes() != "||" || strings.Contains(text, outOfReach) {
		t.Errorf("the window gave up at once:\n%s", text)
	}
	w.noted(outOfReach + "||" + outOfReach)
	w.lists("0: A 1: Here 2: B")
	two.back()
	w.noted(outOfReach + "||")
	one.fail()
	w.wait("failed check", func() bool { known, ok := reach.Last(w.projects.folders[0]); return ok && known.Err != nil })
	w.noted(outOfReach + "||")
	w.lists("0: A 1: Here 2: B")
}

func TestDriveHangsAtTheStartUnderAnotherName(t *testing.T) {
	folder := func(name string) string {
		path := filepath.Join(t.TempDir(), name)
		if err := os.Mkdir(path, 0o700); err != nil {
			t.Fatal(err)
		}
		return path
	}
	t.Setenv("MUXON_HOME", testutil.OtherName(t, folder("the home folder of muxon")))
	d := newDrive(t)
	name := testutil.OtherName(t, d.project("a project with a long name", "A"))
	d.other = filepath.Dir(name)
	saveProjects(t, name)
	d.hang()
	w := openWindow(t, NewWindow(Options{}))
	w.noted(outOfReach)
	w.lists("0: A")
	d.back()
	w.noted("")
	w.lists("0: A")
}

func TestDriveHangsWhenTheUserComesBack(t *testing.T) {
	w := openProjects(t, Options{})
	d := newDrive(t)
	w.projects.recheck = 50 * time.Millisecond
	good := w.openWith("Here")
	folders := []string{good}
	for _, name := range []string{"a", "b", "c"} {
		folders = append(folders, d.project(name, name))
	}
	addProjects(t, folders...)
	w.projects.refresh()
	list := "0: *New session Here 1: a 2: b 3: c"
	w.lists(list)
	repositories := len(w.projects.repositories)
	d.hang()
	w.focused()
	w.wait("checks", func() bool { return d.waiting() == 3 })
	for range 5 {
		w.focused()
		w.layout()
	}
	if got := d.waiting(); got != 3 {
		t.Errorf("%d calls wait for three folders", got)
	}
	if w.notes() != "|||" || w.listed() != list {
		t.Errorf("before the patience ends, the window lists %q with %q", w.listed(), w.notes())
	}
	w.noted("|" + strings.Repeat("|"+outOfReach, 3)[1:])
	d.fail()
	w.wait("failed check", func() bool { known, _ := reach.Last(folders[1]); return known.Err != nil })
	w.noted("|" + strings.Repeat("|"+outOfReach, 3)[1:])
	if w.listed() != list || len(w.projects.repositories) != repositories || repositories != 3 {
		t.Errorf("the window lists %q, and %d repositories", w.listed(), len(w.projects.repositories))
	}
	d.back()
	w.noted("|||")
	w.lists(list)
	w.noProblems()
}

// openOn opens a project on a drive, and another one that stays.
func openOn(t *testing.T) (w *testWindow, d *drive, folder string) {
	t.Helper()
	w = openProjects(t, Options{})
	w.openWith("Here")
	d = newDrive(t)
	folder = d.project("a", "Old")
	w.openProject(folder)
	w.wait("project on the drive", func() bool { return w.chat.session.Workspace() == folder })
	w.lists("0: Here 1: *New session Old")
	return w, d, folder
}

func TestDriveHangsWhileTheUserSwitches(t *testing.T) {
	w, d, folder := openOn(t)
	w.runForever()
	w.lists("0: Here 1: *Think forever Old")
	running := w.chat.session
	d.hang()
	w.click("project-0")
	w.wait("other project", func() bool { return w.chat.session != running })
	w.click(sessionRowID(1, running.ID()))
	if w.chat.session != running {
		t.Error("the session that runs on the drive does not come back at once")
	}
	for _, tab := range []string{"Files", "Docs", "Worktrees", "Changes"} {
		w.togglePanel()
		w.turnToTab(tab)
		w.togglePanel()
	}
	w.click("collapse-1")
	w.layout()
	w.click("collapse-all")
	w.layout()
	w.click("collapse-all")
	w.layout()
	w.projects.moveProject(folder, 0)
	w.layout()
	w.projects.moveProject(folder, 1)
	w.layout()
	w.click("project-menu-1")
	w.keys(fluidui.KeyEscape)
	running.Cancel()
	d.back()
	w.wait("end", func() bool { return !running.Running() })
}

func TestDriveHangsWhileAGoalIsSent(t *testing.T) {
	w, d, _ := openOn(t)
	session := w.chat.session
	w.chat.attachments.add([]string{savePNG(t, "zorp.png")})
	w.wait("picture", func() bool { return len(w.chat.attachments.items) == 1 })
	d.hang()
	send := func(text string) {
		t.Helper()
		w.chat.prompt.SetValue(text)
		if !w.chat.prompt.Submit() {
			t.Fatal("the prompt did not submit")
		}
		w.layout()
	}
	send("Fix it")
	w.wait("word about the folder", w.shows("Your goal waits for the project folder"))
	send("Fix it twice")
	if got := w.chat.prompt.Value(); got != "Fix it twice" || session.Running() {
		t.Errorf("the prompt box has %q, and a goal runs: %t", got, session.Running())
	}
	w.click("waits-cancel")
	w.wait("text", func() bool { return w.chat.prompt.Value() == "Fix it\nFix it twice" })
	if len(w.chat.attachments.items) != 1 || w.chat.waits.shown.Get() || session.Title() != "" {
		t.Errorf("after cancelling there are %d pictures, and the session is called %q", len(w.chat.attachments.items), session.Title())
	}

	send("Fix the test")
	w.wait("word about the folder", w.shows("Your goal waits for the project folder"))
	w.click("project-0")
	w.wait("other project", func() bool { return w.chat.session != session })
	d.back()
	w.wait("goal", func() bool { return session.Title() == "Fix the test" })
	w.wait("end of the goal", func() bool { return !session.Running() })
	w.noProblems()
}

func TestDriveHangsWhileAProjectIsOpened(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("Here")
	d := newDrive(t)
	folder := d.project("a", "Old")
	addProjects(t, folder)
	w.projects.refresh()
	w.lists("0: *New session Here 1: Old")
	opened := 0
	open := w.openSession
	w.openSession = func(opt app.OpenOptions) (*app.Session, app.Start, error) {
		opened++
		return open(opt)
	}
	before := w.chat.session
	d.hang()
	w.click("project-1")
	w.click("project-1")
	w.wait("word about the project", w.shows("Opening a…"))
	w.click("opens-cancel")
	if text := w.text(); strings.Contains(text, "Opening a…") || w.chat.session != before {
		t.Errorf("after cancelling the window shows:\n%s", text)
	}
	d.back()
	w.click("project-1")
	w.wait("project", func() bool { return w.chat.session.Workspace() == folder })
	here := w.chat.session
	w.ui.Flush()
	if w.chat.session != here || opened > 2 {
		t.Errorf("the project was opened %d times", opened)
	}

	d.hang()
	w.click(sessionRowID(1, "Old"))
	w.wait("word about the project", w.shows("Opening a…"))
	w.click(sessionRowID(0, "Here"))
	w.wait("other session", func() bool { return w.chat.session.ID() == "Here" })
	d.back()
	w.wait("late answer", func() bool { return len(w.loading) == 0 })
	if w.chat.session.ID() != "Here" {
		t.Error("the session that came late took the place of the one that the user chose since")
	}
	w.noProblems()
}

func TestDriveHangsWhileTheUserTrustsIt(t *testing.T) {
	const question, note = "Trust this workspace?", "waits for the project folder"
	w := openProjects(t, Options{})
	d := newDrive(t)
	folder := filepath.Join(d.root, "zorp")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	w.openProject(folder)
	w.wait("question", w.shows(question))
	w.click("ask-0")
	d.hang()
	w.chat.prompt.SetValue("Fix it")
	w.chat.prompt.Submit()
	w.wait("question", w.shows(question))
	w.click("ask-2")
	w.wait("word about the folder", w.shows(note))
	if w.asking != 0 || !w.chat.session.Trusted() {
		t.Errorf("%d questions are open, trusted %t", w.asking, w.chat.session.Trusted())
	}
	w.click("waits-cancel")
	w.wait("text", func() bool { return w.chat.prompt.Value() == "Fix it" })
	d.back()
	w.wait("saved trust", func() bool { return security.IsTrustedRoot(folder) })
	w.noProblems()
}

func TestDriveHangsWithADocument(t *testing.T) {
	w, d, folder := openOn(t)
	for _, name := range []string{"one.md", "two.md"} {
		write(t, folder, name, "[other](two.md)\n")
	}
	w.togglePanel()
	w.turnToTab("Docs")
	show := func(name string) {
		t.Helper()
		w.chat.openPage(name)
		w.wait("page "+name, func() bool { return w.docs().page.Path == name })
	}
	show("one.md")
	show("two.md")
	w.wait("text", func() bool { return w.docs().textOf != "" })
	d.hang()
	w.docs().step(-1)
	w.layout()
	w.docs().follows("one.md")
	w.layout()
	w.chat.openPage("one.md")
	w.layout()
	if got := w.docs().page.Path; got != "two.md" {
		t.Errorf("the page is %s before the drive answers", got)
	}
	if err := w.dropped([]string{filepath.Join(folder, "a.zz")}); err != nil {
		t.Error(err)
	}
	d.back()
	w.wait("page one.md", func() bool { return w.docs().page.Path == "one.md" })
}

func TestDriveHangsWhileTheWindowCloses(t *testing.T) {
	var began time.Time
	t.Run("close", func(t *testing.T) {
		d := newDrive(t)
		t.Cleanup(func() {
			if took := time.Since(began); took > 2*closePatience {
				t.Errorf("the window needed %s to close", took)
			}
		})
		w := openProjects(t, Options{})
		folder := d.project("a", "Old")
		w.openProject(folder)
		w.wait("project on the drive", func() bool { return w.chat != nil && w.chat.session.Workspace() == folder })
		d.hang()
		w.togglePanel()
		w.turnToTab("Files")
		w.chat.openPage("a.zz")
		w.projects.refresh()
		w.wait("unreachable folder", w.shows(outOfReach))
		began = time.Now()
	})
}

func TestDriveWithASessionUnderAnotherName(t *testing.T) {
	w, _, folder := openOn(t)
	names := []string{strings.ToUpper(folder)}
	if link := filepath.Join(t.TempDir(), "link"); os.Symlink(folder, link) == nil {
		names = append(names, link)
	}
	info, err := os.Stat(folder)
	if err != nil {
		t.Fatal(err)
	}
	names = slices.DeleteFunc(names, func(name string) bool {
		other, err := os.Stat(name)
		return err != nil || !os.SameFile(info, other)
	})
	for _, name := range names {
		w.click("project-0")
		w.wait("other project", func() bool { return w.chat.session.Project() != folder })
		w.openProject(folder)
		w.wait("project", func() bool { return w.chat.session.Project() == folder })
		session := w.chat.session
		w.ui.Flush()
		w.openProject(name)
		w.wait("end of the look", func() bool { _, known := reach.Last(name); return known })
		w.layout()
		if w.chat.session != session || len(w.loading) != 0 {
			t.Errorf("%s opened another session", name)
		}
		if folders, err := recent.Projects(); err != nil || len(folders) != 2 {
			t.Errorf("the projects are %q, %v", folders, err)
		}
	}
}
