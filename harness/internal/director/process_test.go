package director

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

func processCall(t *testing.T, id string, args map[string]any) provider.Response {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "process", Arguments: raw}}, FinishReason: "tool_calls"}
}

func startCall(t *testing.T, id, name string, steps ...string) provider.Response {
	t.Helper()
	return processCall(t, id, map[string]any{"action": "start", "name": name, "argv": testutil.Program(t, steps...)})
}

func newProcesses(t *testing.T) *process.Manager {
	t.Helper()
	m := process.NewManager(nil)
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	return m
}

// withProcesses lets the model run commands and keep them running in m.
func withProcesses(m *process.Manager, outputs *[]string) func(*Config) {
	return func(cfg *Config) {
		cfg.Interactive, cfg.Processes = true, m
		cfg.AskCommand = func(context.Context, tools.CommandRequest) (tools.Answer, error) {
			return tools.Answer{Decision: tools.AllowOnce}, nil
		}
		cfg.OnTool = func(act ToolActivity) {
			if act.Done && outputs != nil {
				*outputs = append(*outputs, act.Output)
			}
		}
	}
}

func TestProcessIsOfferedLikeCommands(t *testing.T) {
	for _, tt := range []struct {
		name string
		edit func(*Config)
		want bool
	}{
		{"interactive", func(*Config) {}, true},
		{"no manager", func(cfg *Config) { cfg.Processes = nil }, false},
		{"read-only", func(cfg *Config) { cfg.Permission = "read-only" }, false},
		{"headless", func(cfg *Config) { cfg.Interactive = false }, false},
		{"headless yolo", func(cfg *Config) { cfg.Interactive, cfg.Permission, cfg.AutoApprove = false, "full", true }, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var outputs []string
			runIn(t, t.TempDir(), []provider.Response{processCall(t, "1", map[string]any{"action": "list"}), finishCall("f", `{"summary":"done"}`)}, func(cfg *Config) {
				withProcesses(newProcesses(t), &outputs)(cfg)
				tt.edit(cfg)
			})
			if got := strings.Contains(outputs[0], "no processes"); got != tt.want {
				t.Errorf("output %q, want the tool offered: %t", outputs[0], tt.want)
			}
		})
	}
}

func TestProcessLivesOverGoals(t *testing.T) {
	dir, m := t.TempDir(), newProcesses(t)
	var outputs []string
	runIn(t, dir, []provider.Response{startCall(t, "1", "web", "serve", "wait"), {Text: "It runs."}}, withProcesses(m, &outputs))
	url := ""
	for _, field := range strings.Fields(outputs[0]) {
		if strings.HasPrefix(field, "http://") {
			url = field
		}
	}
	if !testutil.Answers(url) {
		t.Fatalf("no answer from %q after the first goal", url)
	}

	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if out, err := Run(ctx, Config{Workspace: dir, Trusted: true, Processes: m}); err != nil || out.State != StateCancelled {
		t.Fatalf("Run() = %+v, %v, want it cancelled", out, err)
	}

	outputs = nil
	runIn(t, dir, []provider.Response{
		processCall(t, "1", map[string]any{"action": "read", "name": "web"}),
		processCall(t, "2", map[string]any{"action": "stop", "name": "web"}),
		{Text: "It is stopped."},
	}, withProcesses(m, &outputs))
	if !strings.Contains(outputs[0], `"web" is running`) || !strings.Contains(outputs[0], url) {
		t.Errorf("read in the second goal = %q", outputs[0])
	}
	if testutil.Answers(url) {
		t.Error("the server still answers after the model stopped it")
	}
}

func TestReadingAProcessIsNoLoop(t *testing.T) {
	detected := func(script ...provider.Response) bool {
		out := runIn(t, t.TempDir(), append(script, provider.Response{Text: "Done."}, provider.Response{Text: "Done."}), withProcesses(newProcesses(t), nil))
		for _, msg := range out.History {
			if strings.Contains(msg.Content, "without progress") {
				return true
			}
		}
		return false
	}
	read := func(i int) provider.Response {
		return processCall(t, fmt.Sprint("r", i), map[string]any{"action": "read", "name": "p"})
	}
	list := processCall(t, "l", map[string]any{"action": "list"})
	if detected(startCall(t, "1", "p", "wait"), read(1), read(2), read(3), read(4), list, list, list, list) {
		t.Error("reading a running process counts as a loop")
	}
	if !detected(startCall(t, "1", "p", "exit=0"), read(1), read(2), read(3), read(4)) {
		t.Error("reading an ended process again and again is not a loop")
	}
	fail := startCall(t, "1", "p", "exit=1")
	if !detected(fail, fail, fail, fail) {
		t.Error("starting a command that fails again and again is not a loop")
	}
}

func TestFilesOfAProcessAreVerified(t *testing.T) {
	for name, end := range map[string]provider.Response{"finish": finishCall("f", `{"summary":"done"}`), "answer": {Text: "Done."}} {
		t.Run(name, func(t *testing.T) {
			dir, m := t.TempDir(), newProcesses(t)
			for file, text := range map[string]string{
				"go.mod": "module example.com/m\n\ngo 1.21\n", "main.go": "package main\n\nfunc main() {}\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, file), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			first := runIn(t, dir, []provider.Response{startCall(t, "1", "p", "sleep=4s", "files=out.txt", "wait"), end}, withProcesses(m, nil))
			if first.Reason == "verified" {
				t.Fatalf("the first goal ended as %+v although nothing changed", first)
			}
			m.Find("p").WaitForEnd(t.Context(), 4*time.Second)
			second := runIn(t, dir, []provider.Response{
				processCall(t, "1", map[string]any{"action": "read", "name": "p", "wait_seconds": 1}), end,
			}, withProcesses(m, nil))
			if second.State != StateDone || second.Reason != "verified" {
				t.Errorf("the second goal ended as %s %s, want done verified", second.State, second.Reason)
			}
		})
	}
}
