package director

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func runEmptyWorkspace(t *testing.T, interactive bool, script []provider.Response, ask func(context.Context, string, []string) (string, error)) Outcome {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv("MUXON_VERIFY_CMD", "")
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	out, err := Run(context.Background(), Config{
		Goal: "hey", Workspace: t.TempDir(), Trusted: true, Interactive: interactive, RegisterAllTools: true,
		MuxonVersion: "t", Provider: scripted.New(script), Manifest: manifest,
		TracePath: filepath.Join(t.TempDir(), "t.jsonl"), MaxRounds: 10, AskUser: ask,
	})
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

func TestEmptyWorkspaceHeadlessNeedsVerifyCommand(t *testing.T) {
	out := runEmptyWorkspace(t, false, nil, nil)
	if out.Reason != "no_verify_command" || out.ExitCode != 3 {
		t.Fatalf("Run() = %+v, want no_verify_command with exit 3", out)
	}
}

func TestChangedWorkspaceAsksForVerifyCommand(t *testing.T) {
	tests := []struct {
		name        string
		answers     []string
		wantReason  string
		wantCommand string
	}{
		{name: "command", answers: []string{"go version"}, wantReason: "verified", wantCommand: "go version"},
		{name: "unknown command asks again", answers: []string{"muxon-no-such-program", "go version"}, wantReason: "verified", wantCommand: "go version"},
		{name: "skip", answers: []string{skipVerifyChoice}, wantReason: "unverified"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			asked := 0
			out := runEmptyWorkspace(t, true, writeAndFinish(t, "notes.txt", "hello\n"), func(context.Context, string, []string) (string, error) {
				if asked >= len(tt.answers) {
					t.Fatal("asked more often than expected")
				}
				asked++
				return tt.answers[asked-1], nil
			})
			if out.State != StateDone || out.Reason != tt.wantReason || out.VerifyCommand != tt.wantCommand {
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
