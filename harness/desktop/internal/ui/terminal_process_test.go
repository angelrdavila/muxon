package ui

import (
	"bufio"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

const backgroundKey = "MUXON_TEST_BACKGROUND"

// TestBackgroundProgram is the program that process tests run. It prints each line that
// is added to a file, and ends after the line "end".
func TestBackgroundProgram(t *testing.T) {
	name := os.Getenv(backgroundKey)
	if name == "" {
		t.Skip("only runs as a subprocess")
	}
	fmt.Print("ready\nat the start of a line\n")
	file, err := os.Open(name)
	if err != nil {
		t.Fatal(err)
	}
	for in := bufio.NewReader(file); ; {
		line, err := in.ReadString('\n')
		if err != nil {
			time.Sleep(10 * time.Millisecond)
			continue
		}
		fmt.Print(line)
		if line == "end\n" {
			os.Exit(3)
		}
	}
}

// starting returns the replies of a model that starts processes with those names, one in
// each goal. say makes them print a line.
func starting(t *testing.T, names ...string) (model provider.Provider, say func(line string)) {
	t.Helper()
	file, err := os.OpenFile(filepath.Join(t.TempDir(), "lines"), os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = file.Close() })
	t.Setenv(backgroundKey, file.Name())
	var replies []provider.Response
	for _, name := range names {
		replies = append(replies, calling(t, "process", map[string]any{
			"action": "start", "name": name, "argv": []string{os.Args[0], "-test.run=^TestBackgroundProgram$"},
		}), provider.Response{Text: "It runs."})
	}
	return scripted.New(replies), func(line string) {
		if _, err := file.WriteString(line + "\n"); err != nil {
			t.Fatal(err)
		}
	}
}

// runGoal sends a goal and waits for its end.
func (w *terminalWindow) runGoal() {
	w.t.Helper()
	w.chat.session.SetAuto(true)
	w.submit("Run it")
	w.wait("end of the goal", func() bool { return !w.chat.session.Running() && !w.chat.prompt.Busy() })
}

func (w *terminalWindow) processTerminals() []string {
	var names []string
	for _, t := range w.tab.open.all {
		if t.proc != nil {
			names = append(names, t.title.Get())
		}
	}
	return names
}

func TestProcessOfTheAgent(t *testing.T) {
	model, say := starting(t, "web")
	w := openTerminals(t, newSession(t, model))
	w.click("panel-toggle")
	w.layout()
	if strings.Contains(w.text(), "running") {
		t.Errorf("something runs at the start:\n%s", w.text())
	}
	w.runGoal()
	w.wait("the count", w.shows("1 running"))
	w.click("status-running")
	w.layout()
	w.expectScreen("ready\nat the start of a line")
	terminal := w.at()
	if terminal.proc == nil || w.width("panel") == 0 || len(w.started()) > 0 {
		t.Fatalf("the terminal is %q in a panel of %.0f, with %d shells", terminal.name(), w.width("panel"), len(w.started()))
	}
	if text := w.text(); !strings.Contains(text, " · running") || strings.Contains(text, "Start a new one") {
		t.Errorf("the window shows:\n%s", text)
	}
	w.typeLine("typed")
	w.clipboard.text = "pasted"
	w.pressKey(fluidui.KeyV, fluidui.Modifiers{Control: true, Shift: true})
	say("more output")
	w.expectScreen("more output")
	if text := terminal.text(); strings.Contains(text, "typed") || strings.Contains(text, "pasted") {
		t.Errorf("the user can type:\n%s", text)
	}
	w.pressKey(fluidui.KeyTab, fluidui.Modifiers{})
	if focus := w.ui.Focused(); focus == terminal.id {
		t.Error("Tab does not leave the process")
	}
	w.click(terminal.id + "-stop")
	w.wait("the end", terminal.over.Get)
	if text := w.text(); !strings.Contains(text, "stopped by you") || !strings.Contains(text, "web (ended)") || strings.Contains(text, "1 running") {
		t.Errorf("after the stop the window shows:\n%s", text)
	}
	if info := terminal.proc.Info(); info.State != process.Stopped || !info.ByUser {
		t.Errorf("Info() = %+v, want stopped by the user", info)
	}
	w.expectNoProblems()
}

func TestProcessBesideTheTerminalsOfTheUser(t *testing.T) {
	model, say := starting(t, "web", "web", "api")
	empty := func() {
		if err := os.Truncate(os.Getenv(backgroundKey), 0); err != nil {
			t.Fatal(err)
		}
	}
	w := openTerminals(t, newSession(t, model))
	w.turnTo("Terminal")
	w.typeLine("echo zorp-$((40+2))")
	w.expectScreen("zorp-42")
	shell := w.at()
	w.runGoal()
	w.wait("the process", func() bool { return len(w.processTerminals()) == 1 })
	if w.at() != shell {
		t.Error("the process takes the place of the terminal")
	}
	first := w.tab.open.all[1]
	w.click(first.id + "-button")
	w.expectScreen("ready")
	say("end")
	w.wait("the end", first.over.Get)
	if text := w.text(); !strings.Contains(text, "ended with exit code 3") {
		t.Errorf("after the end the window shows:\n%s", text)
	}

	empty()
	say("next")
	w.runGoal()
	w.wait("the new process", func() bool { return slices.Equal(w.processTerminals(), []string{"web"}) })
	if at := w.at(); at == first || at.proc == nil {
		t.Errorf("%q is on the screen, want the new process", at.name())
	}
	w.expectScreen("next")

	w.runGoal()
	w.wait("another process", func() bool { return len(w.processTerminals()) == 2 })
	web := w.at().proc
	w.click("terminal-close")
	w.wait("the stop", web.Over)
	w.wait("the count", w.shows("1 running"))
	if names := w.processTerminals(); !slices.Equal(names, []string{"api"}) {
		t.Errorf("after closing one the processes are %q", names)
	}
	w.expectNoProblems()
}

func TestLeaveASessionWithAProcess(t *testing.T) {
	model, _ := starting(t, "web", "api")
	session, other := newSession(t, model), newSession(t, nil)
	w := openTerminals(t, session)
	w.turnTo("Terminal")
	w.runGoal()
	w.runGoal()
	w.wait("the processes", func() bool { return slices.Equal(w.processTerminals(), []string{"web", "api"}) })
	for w.at() == nil || w.at().title.Get() != "api" {
		w.click(w.tab.open.all[len(w.tab.open.all)-1].id + "-button")
	}
	w.click("terminal-close")
	w.wait("the stop", func() bool { return len(session.LiveProcesses()) == 1 })
	for w.at() == nil || w.at().title.Get() != "web" {
		w.click(w.tab.open.all[len(w.tab.open.all)-1].id + "-button")
	}

	w.show(other)
	w.layout()
	if names := w.processTerminals(); len(names) != 0 || strings.Contains(w.text(), "1 running") {
		t.Errorf("the other session shows %q:\n%s", names, w.text())
	}
	if len(session.LiveProcesses()) != 1 || w.shows("Stop what runs in the background?")() {
		t.Error("leaving the session stopped the process, or asked about it")
	}

	on := target{folder: session.Workspace(), session: session.ID()}
	w.remove(on, state.Session{Title: "Run it"})
	w.layout()
	if text := w.text(); !strings.Contains(text, "Deleting it stops what runs in the background: web") || !strings.Contains(text, "Stop and delete") {
		t.Errorf("the question is:\n%s", text)
	}
	w.click("ask-0")

	w.openSaved(on.folder, on.session)
	w.wait("the process again", func() bool { return slices.Equal(w.processTerminals(), []string{"web"}) })
	w.expectScreen("ready")
	if w.chat.session != session || !w.shows("1 running")() {
		t.Errorf("after coming back the window shows:\n%s", w.text())
	}
	w.openSaved(other.Workspace(), other.ID())
	w.expectNoProblems()
}

func TestProcessesOfASessionThatIsShownLater(t *testing.T) {
	model, _ := starting(t, "web")
	session := newSession(t, model)
	session.SetAuto(true)
	ended := make(chan struct{}, 1)
	_, stop := session.Subscribe(func(ev app.Event) {
		if _, ok := ev.(app.GoalFinished); ok {
			ended <- struct{}{}
		}
	})
	defer stop()
	if err := session.Send("Run it"); err != nil {
		t.Fatal(err)
	}
	<-ended
	w := openTerminals(t, session)
	w.turnTo("Terminal")
	w.expectScreen("ready")
	if len(w.started()) > 0 {
		t.Error("a shell started beside the process")
	}
}
