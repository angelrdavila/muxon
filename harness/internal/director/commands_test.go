package director

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"runtime"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

func TestCommandsOffered(t *testing.T) {
	ask := func(context.Context, tools.CommandRequest) (tools.CommandAnswer, error) {
		return tools.CommandAnswer{}, nil
	}
	tests := []struct {
		name string
		cfg  Config
		want bool
	}{
		{"interactive edit asks", Config{Interactive: true, AskCommand: ask}, true},
		{"interactive read-only", Config{Interactive: true, AskCommand: ask, Permission: "read-only"}, false},
		{"interactive full", Config{Interactive: true, Permission: "full"}, true},
		{"headless edit", Config{Permission: "edit", AutoApprove: true}, false},
		{"headless full", Config{Permission: "full"}, false},
		{"headless yolo", Config{Permission: "full", AutoApprove: true}, true},
		{"benchmark", Config{Permission: "full", AutoApprove: true, BenchmarkPolicy: &tools.BenchmarkPolicy{}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commandsOffered(tt.cfg); got != tt.want {
				t.Errorf("commandsOffered() = %t, want %t", got, tt.want)
			}
		})
	}
}

func shellCall(t *testing.T, id string, argv ...string) provider.Response {
	t.Helper()
	args, err := json.Marshal(map[string]any{"argv": argv})
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "shell", Arguments: args}}, FinishReason: "tool_calls"}
}

// runWithCommands runs a scripted goal in an empty folder and allows its commands.
func runWithCommands(t *testing.T, script []provider.Response) Outcome {
	t.Helper()
	return runIn(t, t.TempDir(), script, func(cfg *Config) {
		cfg.Interactive = true
		cfg.AskUser = func(_ context.Context, question string, _ []string) (string, error) {
			t.Errorf("unexpected question %q", question)
			return "", nil
		}
		cfg.AskCommand = func(context.Context, tools.CommandRequest) (tools.CommandAnswer, error) {
			return tools.CommandAnswer{Decision: tools.AllowOnce}, nil
		}
	})
}

func TestCommandThatChangesFilesIsVerified(t *testing.T) {
	out := runWithCommands(t, []provider.Response{
		shellCall(t, "1", "go", "mod", "init", "example.com/m"),
		writeCall(t, "2", "main.go", "package main\n\nfunc main() {}\n"),
		{Text: "Done."},
	})
	if out.State != StateDone || out.Reason != "verified" {
		t.Fatalf("Run() = %+v, want done verified", out)
	}
}

func TestCommandAloneCountsAsChange(t *testing.T) {
	out := runWithCommands(t, []provider.Response{
		shellCall(t, "1", "go", "mod", "init", "example.com/m"),
		{Text: "Done."},
		{Text: "There is nothing to test."},
	})
	if out.Reason == "answered" {
		t.Fatalf("Run() = %+v, want the new go.mod to be checked", out)
	}
}

func TestReadOnlyCommandNeedsNoVerify(t *testing.T) {
	out := runWithCommands(t, []provider.Response{
		shellCall(t, "1", "go", "version"),
		{Text: "You have Go."},
	})
	if out.State != StateDone || out.Reason != "answered" {
		t.Fatalf("Run() = %+v, want done answered", out)
	}
}

func TestCommandAfterFailedVerifyIsCheckedAgain(t *testing.T) {
	broken := writeCall(t, "2", "main_test.go", "package main\n\nfunc broken( {}\n")
	mod := writeCall(t, "1", "go.mod", "module example.com/m\n\ngo 1.21\n")
	done := provider.Response{Text: "All done."}
	verifies := 0
	out := runWithCommands(t, []provider.Response{mod, broken, done, shellCall(t, "3", "go", "version"), done, done})
	for _, msg := range out.History {
		if len(msg.Content) > 14 && msg.Content[:14] == "verify failed:" {
			verifies++
		}
	}
	if out.Reason != "verify_failed" || verifies != 2 {
		t.Fatalf("Run() = %s after %d failed checks, want verify_failed after 2", out.Reason, verifies)
	}
}

func processCall(t *testing.T, id string, args map[string]any) provider.Response {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "process", Arguments: raw}}, FinishReason: "tool_calls"}
}

// TestServer is the program that process tests run. It holds a file the way a server
// holds a port.
func TestServer(t *testing.T) {
	lock := os.Getenv("MUXON_TEST_LOCK")
	if lock == "" {
		t.Skip("only runs as a subprocess")
	}
	if err := os.WriteFile(lock, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	fmt.Println("serving")
	end := make(chan os.Signal, 1)
	signal.Notify(end, syscall.SIGTERM)
	select {
	case <-end:
	case <-time.After(time.Minute):
	}
	_ = os.Remove(lock)
}

// serverGoal is a goal that starts a server and adds a check, which passes only while
// no server runs.
func serverGoal(t *testing.T, more ...provider.Response) []provider.Response {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("a server on Windows is not asked to end, so it can't remove its file")
	}
	lock := filepath.Join(t.TempDir(), "lock")
	t.Setenv("MUXON_TEST_LOCK", lock)
	check := fmt.Sprintf("package m\n\nimport (\n\t\"os\"\n\t\"testing\"\n)\n\nfunc TestAlone(t *testing.T) {\n\tif _, err := os.Stat(%q); err == nil {\n\t\tt.Fatal(\"a server runs\")\n\t}\n}\n", lock)
	return append([]provider.Response{
		processCall(t, "1", map[string]any{"action": "start", "name": "web", "argv": []string{os.Args[0], "-test.run=^TestServer$", "-test.v"}}),
		writeCall(t, "2", "go.mod", "module example.com/m\n\ngo 1.21\n"),
		writeCall(t, "3", "m_test.go", check),
	}, more...)
}

func TestProcessesPauseWhileTheWorkIsChecked(t *testing.T) {
	out := runWithCommands(t, serverGoal(t, provider.Response{Text: "Done."}))
	if out.Reason != "verified" {
		t.Errorf("Run() = %+v, want verified, because the server is paused", out)
	}
	if history := historyText(out.History); !strings.Contains(history, "web is running") {
		t.Errorf("history = %q, want a running server", history)
	}
}

func TestProcessesGoOnAfterTheGoal(t *testing.T) {
	set := process.NewSet()
	t.Cleanup(set.Close)
	dir := t.TempDir()
	run := func(script []provider.Response) Outcome {
		return runIn(t, dir, script, func(cfg *Config) {
			cfg.Interactive, cfg.Processes = true, set
			cfg.AskCommand = func(context.Context, tools.CommandRequest) (tools.CommandAnswer, error) {
				return tools.CommandAnswer{Decision: tools.AllowOnce}, nil
			}
		})
	}
	if out := run(serverGoal(t, provider.Response{Text: "Done."})); out.Reason != "verified" {
		t.Fatalf("Run() = %+v, want verified", out)
	}
	live := set.Live()
	if len(live) != 1 || live[0].Info().State != process.Running {
		t.Fatalf("%d processes run after the goal, want the server", len(live))
	}
	provided := scripted.New([]provider.Response{{Text: "It runs."}})
	runIn(t, dir, nil, func(cfg *Config) { cfg.Interactive, cfg.Processes, cfg.Provider = true, set, provided })
	if asked := fmt.Sprint(provided.Requests()); !strings.Contains(asked, "Still running in the background: web (") {
		t.Errorf("the next goal starts with %q, want what still runs", asked)
	}
}

func TestProcessesEndWithAGoalOnItsOwn(t *testing.T) {
	start := serverGoal(t)[0]
	lock := os.Getenv("MUXON_TEST_LOCK")
	runWithCommands(t, []provider.Response{start, {Text: "It runs."}})
	if _, err := os.Stat(lock); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("Stat() error = %v, want the server gone", err)
	}
}
