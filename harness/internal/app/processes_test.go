package app

import (
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const backgroundKey = "MUXON_TEST_BACKGROUND"

// TestBackgroundProgram is the program that process tests run.
func TestBackgroundProgram(t *testing.T) {
	t.Parallel()
	if os.Getenv(backgroundKey) == "" {
		t.Skip("only runs as a subprocess")
	}
	fmt.Println("\x1b[32mready\x1b[0m\a\r\nwaiting")
	time.Sleep(time.Minute)
}

func startWeb(t *testing.T) provider.Response {
	t.Helper()
	t.Setenv(backgroundKey, "1")
	return toolCall(t, "process", map[string]any{"action": "start", "name": "web", "argv": []string{os.Args[0], "-test.run=^TestBackgroundProgram$"}})
}

func TestProcessesLastUntilTheSessionCloses(t *testing.T) {
	s := NewSession(SessionOptions{Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true, Permission: PermissionFull})
	t.Cleanup(s.Close)
	events := watch(t, s)
	if err := send(t, s, "run it", scripted.New([]provider.Response{startWeb(t), {Text: "It runs."}})); err != nil {
		t.Fatal(err)
	}
	if done := finished(t, events); done.Outcome.Reason != "answered" {
		t.Fatalf("goal ended with %+v", done)
	}
	live := s.LiveProcesses()
	if len(live) != 1 || DescribeProcess(live[0].Info()) != "running" {
		t.Fatalf("%d processes run after the goal, want 1", len(live))
	}
	if out := ProcessOutput(live[0], 2); out != "ready\nwaiting" {
		t.Errorf("ProcessOutput() = %q", out)
	}
	if out := ProcessOutput(live[0], 1); out != "waiting" {
		t.Errorf("ProcessOutput() of a line = %q", out)
	}
	if err := s.Clear(); err != nil || len(s.LiveProcesses()) != 1 {
		t.Errorf("Clear() = %v and %d processes, want it to go on", err, len(s.LiveProcesses()))
	}
	s.Close()
	if info := s.Processes()[0].Info(); info.State != process.Stopped {
		t.Errorf("after Close: %+v, want stopped", info)
	}
}

func TestDescribeProcess(t *testing.T) {
	t.Parallel()
	for want, info := range map[string]process.Info{
		"running":                            {},
		"paused while muxon checks the work": {State: process.Paused},
		"ended with exit code 3":             {State: process.Exited, Code: 3},
		"stopped":                            {State: process.Stopped},
		"stopped by you":                     {State: process.Stopped, ByUser: true},
	} {
		if got := DescribeProcess(info); got != want {
			t.Errorf("DescribeProcess(%+v) = %q, want %q", info, got, want)
		}
	}
	if got := ProcessCommand(process.Info{Argv: []string{"make", "all apps"}}); !strings.HasSuffix(got, `make "all apps"`) {
		t.Errorf("ProcessCommand() = %q", got)
	}
}
