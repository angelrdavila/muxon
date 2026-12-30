package ui

import (
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

// serverSession returns a session in which the model starts web servers with these names
// when it gets a goal.
func serverSession(t *testing.T, names ...string) *app.Session {
	t.Helper()
	var script []provider.Response
	for _, name := range names {
		script = append(script, calling(t, "process", map[string]any{
			"action": "start", "name": name, "argv": testutil.Program(t, "serve", "wait"),
		}))
	}
	session := newSession(t, scripted.New(append(script, provider.Response{Text: "They run."})))
	if err := session.SetAuto(true); err != nil {
		t.Fatal(err)
	}
	return session
}

// addresses returns the addresses that the servers of a session printed.
func addresses(session *app.Session) []string {
	past, stop := session.Subscribe(func(app.Event) {})
	stop()
	var urls []string
	for _, ev := range past.Events {
		if act, ok := ev.(app.ToolActivity); ok && act.Done {
			for _, field := range strings.Fields(act.Output) {
				if strings.HasPrefix(field, "http://") {
					urls = append(urls, field)
				}
			}
		}
	}
	return urls
}

func TestProcessesInTheStatus(t *testing.T) {
	w := open(t, Options{})
	session := serverSession(t, "web", "api")
	w.show(session)
	w.layout()
	if text := w.text(); strings.Contains(text, "running") {
		t.Errorf("the status speaks of processes before one was started:\n%s", text)
	}
	w.submit("start them")
	w.wait("end", func() bool { return !session.Running() && w.widget("processes").Text == "2 processes running" })
	urls := addresses(session)
	if len(urls) != 2 {
		t.Fatalf("addresses = %v", urls)
	}

	w.click("processes")
	for _, want := range []string{"web", "api", "serve wait", "in the project folder", "Stop web", "Stop api"} {
		if text := w.text(); !strings.Contains(text, want) {
			t.Errorf("the list does not show %q:\n%s", want, text)
		}
	}
	w.click("process-stop-0")
	w.wait("one process", func() bool { return w.widget("processes").Text == "1 process running" })
	if testutil.Answers(urls[0]) || !testutil.Answers(urls[1]) {
		t.Error("another process than web was stopped")
	}
	w.click("process-stop-0")
	w.wait("no processes", func() bool { return len(session.Processes()) == 0 && !strings.Contains(w.text(), "process running") })
	if text := w.text(); strings.Contains(text, "Stop api") {
		t.Errorf("the list is still open:\n%s", text)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestLeavingASessionStopsItsProcesses(t *testing.T) {
	for name, leave := range map[string]func(w *testWindow){
		"another session": func(w *testWindow) { w.show(newSession(w.t, nil)) },
		"closed window":   func(w *testWindow) { w.Window.close() },
	} {
		t.Run(name, func(t *testing.T) {
			w := open(t, Options{})
			session := serverSession(t, "web")
			w.show(session)
			w.layout()
			w.submit("start it")
			w.wait("end", func() bool { return !session.Running() && w.widget("processes").Text != "" })
			url := addresses(session)[0]
			leave(w)
			w.closing.Wait()
			w.layout()
			if testutil.Answers(url) || len(session.Processes()) > 0 {
				t.Error("the server still runs")
			}
			if text := w.text(); name == "another session" && strings.Contains(text, "process running") {
				t.Errorf("the status shows the process of the last session:\n%s", text)
			}
		})
	}
}
