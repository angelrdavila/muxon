package director

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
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
