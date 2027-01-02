package ui

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// use gives the open session a model.
func (w *testWindow) use(model provider.Provider) *app.Session {
	w.t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		w.t.Fatal(err)
	}
	w.chat.session.SetConnection(app.Connection{Provider: model, Manifest: manifest})
	return w.chat.session
}

// askCommand makes the open session wait until the user decides about a command. After the
// command the goal goes on once release is closed.
func (w *testWindow) askCommand(release chan struct{}) *app.Session {
	w.t.Helper()
	replies := []provider.Response{calling(w.t, "shell", map[string]any{"argv": []string{"go", "version"}}), {Text: "You have Go."}}
	session := w.use(held{scripted.New(replies), release})
	w.submit("Which go?")
	w.request()
	return session
}

func TestLeaveASessionThatRuns(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("One")
	w.lists("0: *" + state.Untitled + " One")
	running := w.runForever("Half a rep")
	w.lists("0: *Think forever One")
	w.wait("start of the reply", w.shows("Half a rep"))
	w.chat.prompt.SetValue("and then")

	w.click(sessionRowID(0, "One"))
	w.lists("0: Think forever *One")
	if text := w.text(); !running.Running() || w.asking != 0 || !strings.Contains(text, "Think forever, which is working") || strings.Contains(text, "Half a rep") {
		t.Errorf("the goal runs: %t; the window shows:\n%s", running.Running(), text)
	}
	if got := w.chat.prompt.Value(); got != "" {
		t.Errorf("the other session has %q in its prompt box", got)
	}
	idle := w.chat.session

	w.click(sessionRowID(0, running.ID()))
	w.lists("0: *Think forever One")
	if text := w.text(); w.chat.session != running || !w.chat.prompt.Busy() || !strings.Contains(text, "Half a rep") || w.chat.prompt.Value() != "and then" {
		t.Errorf("after coming back the prompt box has %q; the window shows:\n%s", w.chat.prompt.Value(), text)
	}
	w.wait("end of the idle session", func() bool { return idle.Send("x") == app.ErrClosed })

	w.click("new-session-0")
	w.lists("0: *" + state.Untitled + " Think forever One")
	w.click(sessionRowID(0, running.ID()))
	w.wait("running session", func() bool { return w.chat.session == running })
	w.click("prompt::stop")
	w.wait("end of the goal", func() bool { return !running.Running() && !w.chat.prompt.Busy() })
	w.noProblems()
}

func TestAnswerASessionInTheBackground(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("One")
	w.lists("0: *" + state.Untitled + " One")
	release := make(chan struct{})
	session := w.askCommand(release)
	row := w.request()
	w.lists("0: *Which go? One")
	w.click(sessionRowID(0, "One"))
	w.lists("0: Which go? *One")
	w.wait("mark", w.shows("Which go?, which waits for you"))
	w.click("collapse-0")
	w.wait("mark of the project", w.shows("where a session waits for you"))
	w.click("collapse-0")
	w.wait("the session again", w.shows("Which go?, which waits for you"))

	w.click(sessionRowID(0, session.ID()))
	w.wait("the same session", func() bool { return w.chat.session == session })
	if w.request() != row || !strings.Contains(w.text(), "Run this command?") {
		t.Errorf("the question is gone:\n%s", w.text())
	}
	w.click(row + "-card::option:1")
	w.click(sessionRowID(0, "One"))
	w.wait("other session", func() bool { return w.chat.session != session })
	close(release)
	w.wait("end of the goal", w.shows("Which go?, which has ended a goal that you have not seen"))
	w.click(sessionRowID(0, session.ID()))
	w.wait("the answers", func() bool {
		return w.chat.session == session && w.shows("You have Go.")() && w.shows("Allow once")() && !w.shows("not seen")()
	})
	w.noProblems()
}

func TestGoalsInTwoProjects(t *testing.T) {
	w := openProjects(t, Options{})
	w.goals = app.NewGoals(2)
	w.openWith()
	first := w.runForever()
	folder := first.Workspace()
	w.openWith()
	second := w.runForever()
	if !first.Running() || !second.Running() {
		t.Fatal("the two goals do not run at the same time")
	}

	w.newSession(folder)
	w.wait("new session", func() bool { return w.chat.session.Workspace() == folder && w.chat.session != first })
	w.use(endless{scripted.New(nil)})
	w.wait("list", func() bool { return strings.Contains(w.listed(), "*"+state.Untitled) })
	w.submit("Another one")
	w.wait("refusal", func() bool { return len(w.problems()) == 1 })
	if got := w.problems()[0]; !strings.Contains(got, "2 goals are running") || w.chat.prompt.Value() != "Another one" {
		t.Errorf("at the limit the user reads %q, and the prompt box has %q", got, w.chat.prompt.Value())
	}
	second.Cancel()
	w.wait("end of the second goal", func() bool { return !second.Running() })
	w.submit("Another one")
	w.wait("refusal", func() bool { return len(w.problems()) == 2 })
	if got := w.problems()[1]; !strings.Contains(got, "“Think forever”") || !strings.Contains(got, folder) {
		t.Errorf("in a busy folder the user reads %q", got)
	}
	first.Cancel()
	w.wait("end of the first goal", func() bool { return !first.Running() })
	w.submit("Another one")
	w.wait("the goal", w.chat.session.Running)
}

func TestRetireASessionInTheBackground(t *testing.T) {
	for _, tt := range []struct{ action, question, says, after string }{
		{"Archive", "Stop the running goal?", "Stop and archive", "0: *One [1 ]"},
		{"Delete…", deleteQuestion, "Stop and delete", "0: *One"},
	} {
		t.Run(tt.action, func(t *testing.T) {
			w := openProjects(t, Options{})
			folder := w.openWith("One")
			w.lists("0: *" + state.Untitled + " One")
			running := w.runForever()
			w.lists("0: *Think forever One")
			w.click(sessionRowID(0, "One"))
			w.lists("0: Think forever *One")
			shown := w.chat.session

			for range 2 {
				if text := w.asks(0, running.ID(), tt.action, tt.question); !strings.Contains(text, tt.says) || !strings.Contains(text, "“Think forever”") {
					t.Errorf("the question is:\n%s", text)
				}
				if !running.Running() {
					t.Fatal("the goal was stopped before the answer")
				}
				if w.click("ask-0"); !running.Running() {
					t.Fatal("the goal was stopped after a no")
				}
			}
			w.asks(0, running.ID(), tt.action, tt.question)
			w.click("ask-1")
			w.lists(tt.after)
			if running.Running() || w.chat.session != shown || len(w.live) != 1 {
				t.Errorf("the goal runs: %t; %d sessions are live", running.Running(), len(w.live))
			}
			trace := filepath.Join(folder, ".muxon", "sessions", running.ID())
			if exists(t, trace) != (tt.action == "Archive") {
				t.Errorf("the files of the session are there: %t", exists(t, trace))
			}
			w.noProblems()
		})
	}
}

func TestForgetAProjectThatWorks(t *testing.T) {
	w := openProjects(t, Options{})
	folder := w.openWith()
	running := w.runForever()
	w.openWith()
	w.lists("0: Think forever 1: *" + state.Untitled)
	w.forgets(0)
	w.wait("question", w.shows("Stop the running goal?"))
	w.click("ask-0")
	w.lists("0: Think forever 1: *" + state.Untitled)
	if err := recent.Remove(folder); err != nil {
		t.Fatal(err)
	}
	w.projects.refresh()
	w.layout()
	w.lists("0: *" + state.Untitled + " 1: Think forever")
	w.forgets(1)
	w.wait("question", w.shows("Stop and remove the project"))
	w.click("ask-1")
	w.lists("0: *" + state.Untitled)
	w.wait("end of the goal", func() bool { return !running.Running() })
	w.noProblems()
}

func TestChooseASessionTwiceWhileItOpens(t *testing.T) {
	w := openProjects(t, Options{})
	w.openWith("One", "Two")
	w.lists("0: *" + state.Untitled + " Two One")
	for _, id := range []string{"One", "Two", "One", "One"} {
		w.click(sessionRowID(0, id))
	}
	w.lists("0: Two *One")
	for _, id := range []string{"Two", "One", "Two"} {
		w.openSaved(w.chat.session.Workspace(), id)
	}
	w.lists("0: *Two One")
	w.noProblems()
}

func TestCloseTheWindowWithSeveralSessions(t *testing.T) {
	w := openProjects(t, Options{})
	var sessions []*app.Session
	for range 3 {
		w.openWith()
		sessions = append(sessions, w.runForever())
	}
	w.openWith()
	sessions = append(sessions, w.askCommand(nil))
	w.openWith()
	closed := make(chan struct{})
	go func() {
		w.close()
		close(closed)
	}()
	select {
	case <-closed:
	case <-time.After(30 * time.Second):
		t.Fatal("the window does not close")
	}
	for i, session := range sessions {
		if session.Running() || session.Send("x") != app.ErrClosed || session.LastOutcome().State != "cancelled" {
			t.Errorf("session %d goes on: %+v", i, session.LastOutcome())
		}
	}
}
