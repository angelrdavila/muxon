package ui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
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
	w.click("ask-1")
	at := w.inWorktree(folder)
	w.wait("goal in the worktree", func() bool { return w.chat.session.Title() == "Fix the test" })
	if !first.Running() || w.chat.prompt.Value() != "" || content(t, at.Folder, "a.zz") != "one\n" {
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

// place waits until a new session is on the screen that works there.
func (w *testWindow) place(want string) {
	w.t.Helper()
	w.wait("choice of "+want, func() bool {
		return w.chat != nil && w.chat.isNew() && !w.chat.moving && w.chat.place.shown.Get() && w.chat.place.value.Get() == want
	})
}

// pickPlace chooses a place below the prompt with the keyboard.
func (w *testWindow) pickPlace(key fluidui.Key, want string) {
	w.t.Helper()
	if err := w.ui.Focus("place"); err != nil {
		w.t.Fatal(err)
	}
	for _, key := range []fluidui.Key{fluidui.KeyEnter, key, fluidui.KeyEnter} {
		w.pressKey(key, fluidui.Modifiers{})
		w.layout()
	}
	w.place(want)
}

// holdWorktrees makes sessions in a worktree wait until the test calls open.
func (w *testWindow) holdWorktrees() (open func()) {
	held, real := make(chan struct{}), w.openSession
	w.openSession = func(opt app.OpenOptions) (*app.Session, app.Start, error) {
		if opt.Worktree != nil {
			<-held
		}
		return real(opt)
	}
	open = sync.OnceFunc(func() { close(held) })
	w.t.Cleanup(open)
	return open
}

func TestNewSessionInTheFolderOrAWorktree(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	w.lists("0: *" + state.Untitled)
	first := w.chat.session
	w.click("new-session-0")
	w.place(inFolder)
	if w.chat.session != first || w.ui.Focused() != "prompt::input" || w.asking != 0 {
		t.Errorf("a session without a goal was replaced: %t; the focus is on %q", w.chat.session != first, w.ui.Focused())
	}
	w.submit("Paint it red")
	w.wait("end of the goal", func() bool { return !first.Running() })
	w.lists("0: *Paint it red")
	if first.Workspace() != folder || w.chat.place.shown.Get() {
		t.Errorf("the goal ran in %s; the place can still be chosen: %t", first.Workspace(), w.chat.place.shown.Get())
	}

	write(t, folder, "a.zz", "changed\n")
	w.click("new-session-0")
	w.lists("0: *" + state.Untitled + " Paint it red")
	w.place(inFolder)
	w.pickPlace(fluidui.KeyDown, inWorktree)
	w.pickPlace(fluidui.KeyUp, inFolder)
	w.pickPlace(fluidui.KeyDown, inWorktree)
	if made := filepath.Join(os.Getenv("MUXON_HOME"), "worktrees"); exists(t, made) {
		t.Error("a worktree was made before there is a goal")
	}
	model := scripted.New([]provider.Response{{Text: "Done."}})
	w.use(model)
	w.chat.setAuto(true)
	w.submit("Paint it blue")
	at := w.inWorktree(folder)
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() == "Paint it blue" })
	w.lists("0: *Paint it blue Paint it red")
	if got := content(t, at.Folder, "a.zz"); got != "one\n" || w.asking != 0 {
		t.Errorf("a.zz = %q, which is not that of the last commit", got)
	}
	if session := w.chat.session; session.Connection().Provider != model || !session.Auto() || !w.chat.auto.Get() {
		t.Errorf("the goal ran with another model: %t; auto mode is on: %t", session.Connection().Provider != model, session.Auto())
	}
	if w.chat.prompt.Value() != "" || w.chat.place.shown.Get() || w.chat.place.making.Get() || !w.enabled("prompt") {
		t.Errorf("the prompt box has %q, enabled %t", w.chat.prompt.Value(), w.enabled("prompt"))
	}
	w.noProblems()
}

func TestWorktreeFromTheMenu(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	w.click("project-menu-0")
	w.choose("New session in a worktree")
	w.place(inWorktree)
	w.use(scripted.New([]provider.Response{{Text: "Done."}}))
	w.submit("Paint it red")
	at := w.inWorktree(folder)
	id := w.chat.session.ID()
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() != "" })
	w.lists("0: *Paint it red")
	w.act(0, id, "Copy the branch name")
	if w.clipboard.text != at.Branch {
		t.Errorf("copied %q", w.clipboard.text)
	}

	w.newSession(folder)
	w.lists("0: *" + state.Untitled + " Paint it red")
	w.place(inFolder)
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
	w.noProblems()
}

func TestTheDesignGoalStartsInAWorktree(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	w.newInWorktree(folder)
	w.use(scripted.New([]provider.Response{{Text: "Done."}}))
	w.chat.prompt.SetValue("and then")
	w.click("attach")
	w.clickNamed("Write or update the design file")
	w.inWorktree(folder)
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() == "Write DESIGN.md" })
	if got := w.chat.prompt.Value(); got != "and then" {
		t.Errorf("the prompt box has %q", got)
	}
	w.noProblems()
}

// The goal is sent, so it starts even if the user does not wait for the worktree.
func TestLeaveWhileAWorktreeIsMade(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	saveSession(t, folder, "1", "One")
	w.projects.refresh()
	w.lists("0: *" + state.Untitled + " One")
	open := w.holdWorktrees()
	w.newInWorktree(folder)
	w.use(scripted.New([]provider.Response{{Text: "Done."}}))
	from := w.chat.liveSession
	w.submit("Paint it red")
	w.wait("progress", w.shows("Making a worktree…"))
	if w.enabled("prompt") || w.chat.prompt.Value() != "Paint it red" || w.chat.place.shown.Get() {
		t.Errorf("the goal can still be changed: the prompt box has %q", w.chat.prompt.Value())
	}
	w.click(sessionRowID(0, "1"))
	w.lists("0: " + state.Untitled + " *One")
	w.wait("mark", w.shows(state.Untitled+", which is working"))
	w.goBack(from)
	w.layout()
	if w.enabled("prompt") || w.chat.prompt.Value() != "Paint it red" {
		t.Errorf("after coming back, the prompt box has %q", w.chat.prompt.Value())
	}
	w.click("new-session-0")
	w.wait("another new session", func() bool { return w.chat.liveSession != from && w.chat.isNew() })
	here := w.chat.session

	open()
	w.lists("0: *" + state.Untitled + " Paint it red One")
	w.wait("end of the goal", w.shows("Paint it red, which has ended a goal that you have not seen"))
	if w.chat.session != here || !from.over {
		t.Errorf("the user was taken to another session: %t; the empty one is closed: %t", w.chat.session != here, from.over)
	}
	at := slices.IndexFunc(w.live, func(l *liveSession) bool { return l.session.Title() == "Paint it red" })
	if at < 0 || w.live[at].session.Worktree() == nil || w.live[at].draft != "" {
		t.Errorf("the goal did not run in a worktree")
	}
	w.noProblems()
}

// Without git there is nothing to choose, until the project gets a repository.
func TestNewSessionWithoutGit(t *testing.T) {
	w := openProjects(t, Options{})
	if err := config.SetAlwaysWorktree(true); err != nil {
		t.Fatal(err)
	}
	folder := w.openWith("One")
	w.lists("0: *" + state.Untitled + " One")
	w.click("project-menu-0")
	if entries := w.menu(); len(entries) != 1 || w.chat.place.shown.Get() || w.chat.wantsWorktree() {
		t.Errorf("without git, the menu has %+v, and the place can be chosen: %t", entries, w.chat.place.shown.Get())
	}
	w.ui.CloseSelect()
	write(t, folder, "a.zz", "one\n")
	repository(t, folder)
	w.focused()
	w.place(inFolder)
	w.noProblems()
}

func TestAlwaysStartInAWorktree(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openRepository()
	w.place(inFolder)
	set := func() {
		w.click("settings-open")
		w.ready()
		w.click("settings-general")
		w.press("settings-worktree")
	}
	set()
	if text := w.text(); !strings.Contains(w.said(), "start in a worktree") || w.ui.Focused() != "settings-worktree" || !strings.Contains(text, "Start every new session in a worktree") {
		t.Errorf("it says %q, the focus is on %q:\n%s", w.said(), w.ui.Focused(), text)
	}
	if user, err := config.LoadUserConfig(); err != nil || !user.Worktree.Always || !w.settings.worktree.Get() {
		t.Errorf("saved %+v, %v", user.Worktree, err)
	}
	w.click("settings-close")
	w.place(inWorktree)
	w.use(scripted.New([]provider.Response{{Text: "Done."}}))
	w.submit("Paint it red")
	w.inWorktree(folder)
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() != "" })

	w.click("new-session-0")
	w.place(inWorktree)
	w.pickPlace(fluidui.KeyUp, inFolder)
	set()
	set()
	w.click("settings-close")
	w.place(inFolder)
	w.submit("Paint it blue")
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && w.chat.session.Title() != "" })
	if w.chat.session.Workspace() != folder {
		t.Errorf("the choice of the user does not count: the goal ran in %s", w.chat.session.Workspace())
	}
	w.noProblems()
}

func TestTheSettingThatCannotBeSaved(t *testing.T) {
	useHome(t, "")
	path, err := config.UserConfigPath()
	if err != nil {
		t.Fatal(err)
	}
	const broken = "[worktree\n"
	write(t, filepath.Dir(path), filepath.Base(path), broken)
	w := openSettings(t, "")
	w.click("settings-general")
	w.press("settings-worktree")
	if said := w.said(); !strings.Contains(said, "config.toml") || w.settings.worktree.Get() || content(t, filepath.Dir(path), filepath.Base(path)) != broken {
		t.Errorf("it says %q, and the switch is on: %t", said, w.settings.worktree.Get())
	}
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
	w.newInWorktree(folder)
	w.submit("Paint it red")
	w.wait("question about the project", w.shows("Trust this workspace?"))
	w.click("ask-1")
	w.inWorktree(folder)
	if !w.chat.session.Trusted() || w.asking != 0 {
		t.Error("the user is asked again in the worktree")
	}
	w.wait("goal", func() bool { return w.chat.session.Title() == "Paint it red" })
	w.noProblems()
}

func TestWorktreeThatCannotBeMade(t *testing.T) {
	w := openProjects(t, Options{})
	folder := trustedFolder(t)
	inGit(t, folder, "init", "-q")
	w.openProject(folder)
	w.wait("project", func() bool { return w.chat != nil })
	before := w.chat.session
	w.newInWorktree(folder)
	w.submit("Paint it red")
	w.wait("problem", func() bool { return len(w.problems()) == 1 })
	w.wait("list", func() bool { return !w.shows("Making a worktree")() })
	w.layout()
	if w.ui.Focused() != "prompt::input" {
		t.Errorf("the focus is on %q", w.ui.Focused())
	}
	if w.chat.session != before || !strings.Contains(w.problems()[0], "no commit yet") || w.chat.prompt.Value() != "Paint it red" || !w.enabled("prompt") {
		t.Errorf("the user reads %q, and the prompt box has %q", w.problems(), w.chat.prompt.Value())
	}
	w.place(inWorktree)
	w.pickPlace(fluidui.KeyUp, inFolder)
	w.ui.KeyDown(fluidui.KeyTab, false)
	text := w.chat.prompt.Value()
	w.submit(text)
	w.wait("goal in the folder", func() bool { return before.Title() == "Paint it red" })
}
