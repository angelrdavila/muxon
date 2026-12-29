package director

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func TestFinishWithPreexistingFailures(t *testing.T) {
	finishCall := func(preexisting bool) provider.Response {
		args, err := json.Marshal(map[string]any{"summary": "s", "preexisting_failures": preexisting})
		if err != nil {
			t.Fatal(err)
		}
		return provider.Response{ToolCalls: []provider.ToolCall{{ID: "f", Name: "finish", Arguments: args}}, FinishReason: "tool_calls"}
	}
	unrelated := writeCall(t, "1", "notes.txt", "hello\n")
	breaks := writeCall(t, "2", "new_test.go", "package m\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) { t.Error(\"new\") }\n")
	repairs := writeCall(t, "3", "old_test.go", "package m\n")

	tests := []struct {
		name       string
		script     []provider.Response
		wantState  string
		wantReason string
		wantExit   int
		wantText   string
	}{
		{name: "claim holds", script: []provider.Response{unrelated, finishCall(true)},
			wantState: StateDone, wantReason: ReasonPreexistingFailures, wantExit: 3},
		{name: "model is told and then claims", script: []provider.Response{unrelated, finishCall(false), finishCall(true)},
			wantState: StateDone, wantReason: ReasonPreexistingFailures, wantExit: 3, wantText: "found no new failures"},
		{name: "no claim, no end", script: []provider.Response{unrelated, finishCall(false), finishCall(false), finishCall(false)},
			wantState: StateFailed, wantReason: "tool_rounds_exhausted", wantExit: 1, wantText: "found no new failures"},
		{name: "claim does not hold", script: []provider.Response{breaks, finishCall(true), finishCall(true), finishCall(true)},
			wantState: StateFailed, wantReason: "tool_rounds_exhausted", wantExit: 1, wantText: "TestNew"},
		{name: "old failure fixed", script: []provider.Response{repairs, finishCall(false)},
			wantState: StateDone, wantReason: "verified"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			dir := t.TempDir()
			for name, content := range map[string]string{
				"go.mod":      "module example.com/m\n\ngo 1.21\n",
				"old_test.go": "package m\n\nimport \"testing\"\n\nfunc TestOld(t *testing.T) { t.Error(\"old\") }\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			manifest, err := config.LoadEmbeddedManifest()
			if err != nil {
				t.Fatal(err)
			}
			prov := scripted.New(tt.script)
			out, err := Run(context.Background(), Config{
				Goal: "add notes", Workspace: dir, Trusted: true, RegisterAllTools: true, AutoApprove: true, Permission: "full",
				MuxonVersion: "t", Provider: prov, Manifest: manifest, TracePath: filepath.Join(t.TempDir(), "t.jsonl"),
				MaxRounds: 5, DisableEscalation: true,
			})
			if err != nil {
				t.Fatal(err)
			}
			if out.State != tt.wantState || out.Reason != tt.wantReason || out.ExitCode != tt.wantExit {
				t.Errorf("Run() = %s %s %d, want %s %s %d", out.State, out.Reason, out.ExitCode, tt.wantState, tt.wantReason, tt.wantExit)
			}
			var sent strings.Builder
			for _, m := range out.History {
				sent.WriteString(m.Content + "\n")
			}
			if !strings.Contains(sent.String(), tt.wantText) {
				t.Errorf("the model was not told %q:\n%s", tt.wantText, sent.String())
			}
		})
	}
}
