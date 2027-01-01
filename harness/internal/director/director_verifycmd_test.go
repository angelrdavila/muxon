package director

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func runEmptyWorkspace(t *testing.T, interactive bool, script []provider.Response, ask func(context.Context, string, []string) (string, error)) Outcome {
	t.Helper()
	return runIn(t, t.TempDir(), script, func(cfg *Config) {
		cfg.Interactive, cfg.AskUser = interactive, ask
	})
}

// runIn runs a scripted goal in dir with every tool. edit completes the config.
func runIn(t *testing.T, dir string, script []provider.Response, edit func(*Config)) Outcome {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv("MUXON_VERIFY_CMD", "")
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	cfg := Config{
		Goal: "hey", Workspace: dir, Trusted: true, RegisterAllTools: true,
		MuxonVersion: "t", Provider: scripted.New(script), Manifest: manifest,
		TracePath: filepath.Join(t.TempDir(), "t.jsonl"), MaxRounds: 10,
	}
	edit(&cfg)
	out, err := Run(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func writeAndFinish(t *testing.T, path, content string) []provider.Response {
	t.Helper()
	writeArgs, err := json.Marshal(map[string]string{"path": path, "content": content})
	if err != nil {
		t.Fatal(err)
	}
	return []provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "write", Arguments: writeArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "2", Name: "finish", Arguments: json.RawMessage(`{"summary":"added a file"}`)}}, FinishReason: "tool_calls"},
	}
}

func TestEmptyWorkspaceAnswersQuestion(t *testing.T) {
	out := runEmptyWorkspace(t, true, []provider.Response{{Text: "Hi!"}}, nil)
	if out.State != StateDone || out.Reason != "answered" {
		t.Fatalf("Run() = %+v, want done answered", out)
	}
}

func finishCall(id, args string) provider.Response {
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "finish", Arguments: json.RawMessage(args)}}, FinishReason: "tool_calls"}
}

func TestHeadlessWorksWithoutVerifyCommand(t *testing.T) {
	out := runEmptyWorkspace(t, false, []provider.Response{finishCall("1", `{"summary":"nothing to do"}`)}, nil)
	if out.State != StateDone || out.Reason != "no_changes" || out.ExitCode != 0 {
		t.Errorf("without a change: %+v, want done no_changes with exit 0", out)
	}
	out = runEmptyWorkspace(t, false, writeAndFinish(t, "notes.txt", "hello\n"), nil)
	if out.State != StateDone || out.Reason != "unverified" || out.ExitCode != 3 {
		t.Errorf("with a change: %+v, want done unverified with exit 3", out)
	}
}

func TestChangedWorkspaceAsksForVerifyCommand(t *testing.T) {
	const noIdea = `{"summary":"added a file"}`
	tests := []struct {
		name        string
		second      string
		answers     []string
		wantChoices []string
		wantReason  string
		wantCommand string
	}{
		{name: "command", second: noIdea, answers: []string{"go version"}, wantChoices: []string{skipVerifyChoice}, wantReason: "verified", wantCommand: "go version"},
		{name: "unknown command asks again", second: noIdea, answers: []string{"muxon-no-such-program", "go version"}, wantChoices: []string{skipVerifyChoice}, wantReason: "verified", wantCommand: "go version"},
		{name: "skip", second: noIdea, answers: []string{skipVerifyChoice}, wantChoices: []string{skipVerifyChoice}, wantReason: "unverified"},
		{name: "model proposes", second: `{"summary":"s","verify_command":"go version"}`, answers: []string{"go version"}, wantChoices: []string{"go version", skipVerifyChoice}, wantReason: "verified", wantCommand: "go version"},
		{name: "user declines the proposal", second: `{"summary":"s","verify_command":"go version"}`, answers: []string{skipVerifyChoice}, wantChoices: []string{"go version", skipVerifyChoice}, wantReason: "unverified"},
		{name: "proposal that can't run", second: `{"summary":"s","verify_command":"muxon-no-such-program"}`, answers: []string{skipVerifyChoice}, wantChoices: []string{skipVerifyChoice}, wantReason: "unverified"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := 0
			script := append(writeAndFinish(t, "notes.txt", "hello\n"), finishCall("3", tt.second))
			out := runEmptyWorkspace(t, true, script, func(_ context.Context, _ string, choices []string) (string, error) {
				if asked >= len(tt.answers) {
					t.Fatal("asked more often than expected")
				}
				if !slices.Equal(choices, tt.wantChoices) {
					t.Errorf("choices = %q, want %q", choices, tt.wantChoices)
				}
				asked++
				return tt.answers[asked-1], nil
			})
			if out.State != StateDone || out.Reason != tt.wantReason || out.VerifyCommand != tt.wantCommand || out.ExitCode != 0 {
				t.Fatalf("Run() = %+v, want done %s with command %q", out, tt.wantReason, tt.wantCommand)
			}
			if asked != len(tt.answers) {
				t.Errorf("asked %d times, want %d", asked, len(tt.answers))
			}
		})
	}
}

func TestVerifyCommandDetectedAfterChange(t *testing.T) {
	script := writeAndFinish(t, "main.go", "package main\n\nfunc main() {}\n")
	mod, err := json.Marshal(map[string]string{"path": "go.mod", "content": "module example.com/m\n\ngo 1.21\n"})
	if err != nil {
		t.Fatal(err)
	}
	script = append([]provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "0", Name: "write", Arguments: mod}}, FinishReason: "tool_calls"},
	}, script...)
	out := runEmptyWorkspace(t, true, script, func(context.Context, string, []string) (string, error) {
		t.Error("asked for a command although go.mod was created")
		return skipVerifyChoice, nil
	})
	if out.State != StateDone || out.Reason != "verified" {
		t.Fatalf("Run() = %+v, want done verified", out)
	}
}

func writeCall(t *testing.T, id, path, content string) provider.Response {
	t.Helper()
	args, err := json.Marshal(map[string]string{"path": path, "content": content})
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "write", Arguments: args}}, FinishReason: "tool_calls"}
}

func TestClosingMessageAfterChangeIsVerified(t *testing.T) {
	mod := writeCall(t, "1", "go.mod", "module example.com/m\n\ngo 1.21\n")
	broken := writeCall(t, "2", "main_test.go", "package main\n\nfunc broken( {}\n")
	fixed := writeCall(t, "3", "main_test.go", "package main\n")
	done := provider.Response{Text: "All done."}
	tests := []struct {
		name       string
		script     []provider.Response
		wantState  string
		wantReason string
	}{
		{name: "passes", script: []provider.Response{mod, fixed, done}, wantState: StateDone, wantReason: "verified"},
		{name: "fails then fixed", script: []provider.Response{mod, broken, done, fixed, done}, wantState: StateDone, wantReason: "verified"},
		{name: "fails and model gives up", script: []provider.Response{mod, broken, done, {Text: "I can't fix it."}}, wantState: StateFailed, wantReason: "verify_failed"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			out := runEmptyWorkspace(t, true, tt.script, func(context.Context, string, []string) (string, error) {
				t.Error("asked for a command although go.mod was created")
				return skipVerifyChoice, nil
			})
			if out.State != tt.wantState || out.Reason != tt.wantReason {
				t.Fatalf("Run() = %+v, want %s %s", out, tt.wantState, tt.wantReason)
			}
		})
	}
}

func TestLastRoundIsStillVerified(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Run(context.Background(), Config{
		Goal: "add a file", Workspace: t.TempDir(), Trusted: true, Interactive: true, RegisterAllTools: true,
		MuxonVersion: "t", Provider: scripted.New([]provider.Response{writeCall(t, "1", "notes.txt", "hello\n"), {Text: "Added."}}),
		Manifest: manifest, TracePath: filepath.Join(t.TempDir(), "t.jsonl"), MaxRounds: 2, VerifyArgv: []string{"go", "version"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.State != StateDone || out.Reason != "verified" {
		t.Fatalf("Run() = %+v, want done verified", out)
	}
}
