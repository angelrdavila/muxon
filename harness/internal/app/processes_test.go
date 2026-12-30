package app

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

// startServer lets the model start a web server called name in a goal, and returns its
// address.
func startServer(t *testing.T, s *Session, events <-chan Event, name string, steps ...string) string {
	t.Helper()
	start := toolCall(t, "process", map[string]any{
		"action": "start", "name": name, "argv": testutil.Program(t, append(steps, "serve", "wait")...),
	})
	if err := send(t, s, "start it", scripted.New([]provider.Response{start, {Text: "It runs."}})); err != nil {
		t.Fatal(err)
	}
	asked := until(t, events, isKind[CommandAsked])
	if err := s.Decide(asked[len(asked)-1].(CommandAsked).ID, tools.Answer{Decision: tools.AllowOnce}); err != nil {
		t.Fatal(err)
	}
	for _, ev := range until(t, events, isKind[GoalFinished]) {
		if act, ok := ev.(ToolActivity); ok && act.Done {
			for _, field := range strings.Fields(act.Output) {
				if strings.HasPrefix(field, "http://") && testutil.Answers(field) {
					return field
				}
			}
			t.Fatalf("no server answers: %s", act.Output)
		}
	}
	t.Fatal("the model did not start anything")
	return ""
}

func waitForProcesses(t *testing.T, s *Session, events <-chan Event, want int) {
	t.Helper()
	for len(s.Processes()) != want {
		until(t, events, isKind[ProcessesChanged])
	}
}

func TestProcessLivesOverGoals(t *testing.T) {
	s := testSession(t)
	events := watch(t, s)
	url := startServer(t, s, events, "web")

	list := s.Processes()
	if len(list) != 1 || list[0].Name != "web" || !strings.HasSuffix(list[0].Command, "serve wait") ||
		list[0].Place != "in the project folder" || list[0].Stopping {
		t.Fatalf("Processes() = %+v", list)
	}
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := send(t, s, "wait", stuck); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
	s.Cancel()
	if done := finished(t, events); done.Outcome.State != director.StateCancelled {
		t.Fatalf("outcome = %+v, want cancelled", done.Outcome)
	}
	if !testutil.Answers(url) {
		t.Error("the server is gone after a later goal was cancelled")
	}

	if err := s.StopProcess("web"); err != nil {
		t.Fatal(err)
	}
	waitForProcesses(t, s, events, 0)
	if testutil.Answers(url) {
		t.Error("the server still answers after the user stopped it")
	}
	if err := s.StopProcess("web"); err == nil {
		t.Error("StopProcess() of an ended process: no error")
	}

	read := toolCall(t, "process", map[string]any{"action": "read", "name": "web"})
	if err := send(t, s, "read it", scripted.New([]provider.Response{read, {Text: "You stopped it."}})); err != nil {
		t.Fatal(err)
	}
	for _, ev := range until(t, events, isKind[GoalFinished]) {
		if act, ok := ev.(ToolActivity); ok && act.Done && !strings.Contains(act.Output, `"web" was stopped by the user`) {
			t.Errorf("the model read %q", act.Output)
		}
	}
	snapshot, stop := s.Subscribe(func(Event) {})
	stop()
	for _, ev := range snapshot.Events {
		if isKind[ProcessesChanged](ev) {
			t.Error("the conversation holds a change of the processes")
		}
	}
}

func TestCloseStopsProcesses(t *testing.T) {
	for name, running := range map[string]bool{"between goals": false, "during a goal": true} {
		t.Run(name, func(t *testing.T) {
			s := testSession(t)
			events := watch(t, s)
			url := startServer(t, s, events, "web", "child")
			if running {
				stuck := blockingProvider{asked: make(chan struct{}, 1)}
				if err := send(t, s, "wait", stuck); err != nil {
					t.Fatal(err)
				}
				<-stuck.asked
			}
			began := time.Now()
			s.Close()
			if took := time.Since(began); took > 5*time.Second {
				t.Errorf("Close() took %s", took)
			}
			if testutil.Answers(url) || len(s.Processes()) != 0 {
				t.Errorf("after Close() the server answers or is listed: %+v", s.Processes())
			}
			if err := s.StopProcess("web"); !errors.Is(err, ErrClosed) {
				t.Errorf("StopProcess() after Close() = %v, want ErrClosed", err)
			}
		})
	}
}

func TestClearStopsProcesses(t *testing.T) {
	s := testSession(t)
	events := watch(t, s)
	url := startServer(t, s, events, "web", "deaf")
	began := time.Now()
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > 2*time.Second {
		t.Errorf("Clear() took %s, want it to stop processes in the background", took)
	}
	if list := s.Processes(); len(list) != 0 {
		t.Errorf("Processes() after Clear() = %+v", list)
	}
	other := startServer(t, s, events, "web")
	s.Close()
	if testutil.Answers(url) || testutil.Answers(other) {
		t.Error("a server still answers after Clear() and Close()")
	}
}

func TestStopProcessReturnsAtOnce(t *testing.T) {
	s := testSession(t)
	events := watch(t, s)
	startServer(t, s, events, "web", "deaf")
	began := time.Now()
	if err := s.StopProcess("web"); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took > time.Second {
		t.Errorf("StopProcess() took %s", took)
	}
	until(t, events, isKind[ProcessesChanged])
	if list := s.Processes(); len(list) == 1 && !list[0].Stopping {
		t.Errorf("Processes() = %+v, want it to say that the process is stopping", list)
	}
	waitForProcesses(t, s, events, 0)
}

func TestDescribeProcesses(t *testing.T) {
	for n, want := range []string{"", "1 process running", "2 processes running"} {
		if got := DescribeProcesses(make([]Process, n)); got != want {
			t.Errorf("DescribeProcesses() of %d = %q, want %q", n, got, want)
		}
	}
}
