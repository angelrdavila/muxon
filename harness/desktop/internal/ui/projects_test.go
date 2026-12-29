package ui

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/recent"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

// openProjects returns a window with an own home folder. Its sessions use a scripted
// model.
func openProjects(t *testing.T, opt Options) *testWindow {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	w := open(t, Options{})
	w.openSession = func(folder, version string) (*app.Session, app.Start, error) {
		return app.NewSession(app.SessionOptions{Workspace: folder, Version: version, Connection: app.Connection{
			Provider: scripted.New(scripted.FixtureFix()), Manifest: manifest,
		}}), app.Start{}, nil
	}
	if opt.Folder != "" {
		w.openProject(opt.Folder)
	}
	return w
}

func (w *testWindow) shows(text string) func() bool {
	return func() bool { return strings.Contains(w.text(), text) }
}

func TestTrustQuestion(t *testing.T) {
	const question = "Trust this workspace?"
	folder := t.TempDir()
	w := openProjects(t, Options{Folder: folder})
	w.wait("question", w.shows(question))
	text := w.text()
	unbroken := strings.ReplaceAll(text, "\n", "")
	for _, want := range []string{folder, strings.ReplaceAll(app.TrustNotice, "\n", "")} {
		if !strings.Contains(unbroken, want) {
			t.Errorf("the question does not show %q:\n%s", want, text)
		}
	}
	if focus := w.ui.Focused(); focus != "ask-0" || !strings.Contains(text, "Don't trust") {
		t.Errorf("the focus is on %q", focus)
	}
	w.click("ask-0")
	w.layout()
	if focus := w.ui.Focused(); focus != "prompt::input" {
		t.Errorf("after the question the focus is on %q", focus)
	}
	if strings.Contains(w.text(), question) || w.chat.session.Trusted() {
		t.Errorf("after \"Don't trust\": trusted %t\n%s", w.chat.session.Trusted(), w.text())
	}

	w.chat.prompt.SetValue("do it")
	w.chat.prompt.Submit()
	w.wait("question again", w.shows(question))
	if got := w.chat.prompt.Value(); got != "do it" {
		t.Errorf("the prompt has %q", got)
	}
	w.click("ask-1")
	w.wait("goal", w.shows("You: do it"))
	if got := w.chat.prompt.Value(); got != "" || !w.chat.session.Trusted() {
		t.Errorf("after trusting: prompt %q, trusted %t", got, w.chat.session.Trusted())
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestChooseAndDrop(t *testing.T) {
	first, second := t.TempDir(), t.TempDir()
	w := openProjects(t, Options{})
	picks := make(chan string, 2)
	w.pickFolder = func() (string, error) { return <-picks, nil }
	picks <- ""
	w.click("open")
	w.wait("cancelled choice", func() bool { return len(picks) == 0 })
	picks <- first
	w.click("open")
	w.wait("first project", w.shows("Trust this workspace?"))
	old := w.chat.session

	if err := w.dropped([]string{second, first}); err == nil {
		t.Error("two folders were accepted")
	}
	if err := w.dropped([]string{second}); err != nil {
		t.Fatal(err)
	}
	w.wait("second project", func() bool { return w.chat.session != old })
	if got := w.chat.session.Workspace(); got != second {
		t.Errorf("opened %s", got)
	}
	folders, err := recent.Projects()
	if err != nil || !slices.Equal(folders, []string{second, first}) {
		t.Errorf("recent projects = %v, %v", folders, err)
	}
	w.wait("question about the second project", w.shows("Trust this workspace?"))
	if text := w.text(); strings.Count(text, "Trust this workspace?") != 1 {
		t.Errorf("the question about the first project is still open:\n%s", text)
	}
	w.click("ask-0")
	if w.ui.Focused() != "prompt::input" {
		t.Errorf("after the question, the focus is on %q", w.ui.Focused())
	}

	now := w.chat.session
	w.click("project-0")
	w.click("forget-1")
	w.layout()
	if folders, _ := recent.Projects(); !slices.Equal(folders, []string{second}) || w.chat.session != now {
		t.Errorf("after removing: %v; same session %t", folders, w.chat.session == now)
	}
	if strings.Contains(w.text(), first) || len(w.problems()) > 0 {
		t.Errorf("errors %v; the window shows:\n%s", w.problems(), w.text())
	}
}

func TestOpenWhatIsNotAProject(t *testing.T) {
	file := filepath.Join(t.TempDir(), "file.zz")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for _, folder := range []string{file, filepath.Join(t.TempDir(), "gone")} {
		w := openProjects(t, Options{Folder: folder})
		w.wait("error", func() bool { return len(w.problems()) == 1 })
		if w.chat != nil {
			t.Errorf("%s was opened", folder)
		}
	}
	w := openProjects(t, Options{})
	w.openSession = func(string, string) (*app.Session, app.Start, error) {
		return nil, app.Start{}, errors.New("broken settings")
	}
	w.openProject(t.TempDir())
	w.wait("error", func() bool { return len(w.problems()) == 1 })
}

func TestOpenAnotherProjectWhileAGoalRuns(t *testing.T) {
	first, second := newSession(t, endless{scripted.New(nil)}), t.TempDir()
	w := openProjects(t, Options{})
	w.show(first)
	if err := first.Send("think forever"); err != nil {
		t.Fatal(err)
	}
	w.openProject(second)
	w.wait("question", w.shows("Stop the running goal?"))
	w.click("ask-0")
	w.layout()
	if w.chat.session != first || !first.Running() {
		t.Fatal("the goal was stopped")
	}
	w.openProject(second)
	w.wait("question", w.shows("Stop the running goal?"))
	w.click("ask-1")
	w.wait("second project", func() bool { return w.chat.session != first && !first.Running() })
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestProjectNames(t *testing.T) {
	t.Parallel()
	join := filepath.Join
	got := projectNames([]string{join("a", "app"), join("b", "app"), join("b", "other")})
	if want := []string{join("a", "app"), join("b", "app"), "other"}; !slices.Equal(got, want) {
		t.Errorf("names = %q, want %q", got, want)
	}
}

func TestBreakLong(t *testing.T) {
	t.Parallel()
	for text, want := range map[string]string{
		"": "", "short words stay": "short words stay",
		`C:\one\two\three\four x`:    "C:\\one\\\ntwo\\three\\\nfour x",
		"abcdefghijklmnopqrstuvwxyz": "abcdefghij\nklmnopqrst\nuvwxyz",
		"éééééééééééé":               "éééééééééé\néé",
	} {
		got := breakLong(text, 10)
		if got != want || strings.ReplaceAll(got, "\n", "") != text {
			t.Errorf("breakLong(%q) = %q, want %q", text, got, want)
		}
	}
}
