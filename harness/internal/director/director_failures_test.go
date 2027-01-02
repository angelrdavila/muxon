package director

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestFinishWithPreexistingFailures(t *testing.T) {
	t.Parallel()
	finishCall := func(preexisting bool) provider.Response {
		args, err := json.Marshal(map[string]any{"summary": "s", "preexisting_failures": preexisting})
		if err != nil {
			t.Fatal(err)
		}
		return provider.Response{ToolCalls: []provider.ToolCall{{ID: "f", Name: "finish", Arguments: args}}, FinishReason: "tool_calls"}
	}
	unrelated := writeCall(t, "1", "notes.txt", "hello\n")
	breaks := writeCall(t, "2", "new_test.go", "package m\n\nimport \"testing\"\n\nfunc TestNew(t *testing.T) { t.Error(\"new\") }\n")
	mends := writeCall(t, "4", "new_test.go", "package m\n")
	repairs := writeCall(t, "3", "old_test.go", "package m\n")

	tests := []struct {
		name       string
		script     []provider.Response
		wantState  string
		wantReason string
		wantExit   int
		wantText   string
	}{
		{
			name: "a claim before the first check needs a second one", script: []provider.Response{unrelated, finishCall(true), finishCall(true)},
			wantState: StateDone, wantReason: ReasonPreexistingFailures, wantExit: 3, wantText: "did not run this check before your change",
		},
		{
			name: "model is told and then claims", script: []provider.Response{unrelated, finishCall(false), finishCall(true)},
			wantState: StateDone, wantReason: ReasonPreexistingFailures, wantExit: 3, wantText: "did not run this check before your change",
		},
		{
			name: "no claim, no end", script: []provider.Response{unrelated, finishCall(false), finishCall(false), finishCall(false)},
			wantState: StateFailed, wantReason: "tool_rounds_exhausted", wantExit: 1,
		},
		{
			name: "claim with a failure that the last check did not have", script: []provider.Response{unrelated, finishCall(false), breaks, finishCall(true)},
			wantState: StateFailed, wantReason: "tool_rounds_exhausted", wantExit: 1, wantText: "did not accept preexisting_failures:\n--- FAIL: TestNew",
		},
		{
			name: "own failure fixed, old one left", script: []provider.Response{breaks, finishCall(false), mends, finishCall(true)},
			wantState: StateDone, wantReason: ReasonPreexistingFailures, wantExit: 3, wantText: "TestNew",
		},
		{
			name: "old failure fixed", script: []provider.Response{repairs, finishCall(false)},
			wantState: StateDone, wantReason: "verified",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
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
			rounds := len(tt.script)
			for _, resp := range tt.script {
				if resp.ToolCalls[0].Name == "finish" {
					rounds++
				}
			}
			prov := scripted.New(tt.script)
			out, err := Run(context.Background(), Config{
				Goal: "add notes", Workspace: dir, Trusted: true, RegisterAllTools: true, AutoApprove: true, Permission: "full",
				MuxonVersion: "t", Provider: prov, Manifest: manifest, TracePath: filepath.Join(t.TempDir(), "t.jsonl"),
				MaxRounds: rounds, DisableEscalation: true,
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
			if caveat := out.Caveat(); (caveat != "") != (tt.wantReason == ReasonPreexistingFailures) {
				t.Errorf("Caveat() = %q for %s", caveat, out.Reason)
			}
			if !strings.Contains(sent.String(), tt.wantText) {
				t.Errorf("the model was not told %q:\n%s", tt.wantText, sent.String())
			}
		})
	}
}

// TestCountedCheck is the check that TestTheCheckRunsOnlyAfterAChange runs.
func TestCountedCheck(t *testing.T) {
	t.Parallel()
	path := os.Getenv("MUXON_TEST_CHECKS")
	if path == "" {
		t.Skip("only runs as a subprocess")
	}
	f, err := os.OpenFile(path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.WriteString("x"); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
}

type watchedProvider struct {
	provider.Provider
	before func()
}

func (p watchedProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	p.before()
	return p.Provider.Complete(ctx, req)
}

func TestTheCheckRunsOnlyAfterAChange(t *testing.T) {
	for _, tt := range []struct {
		name       string
		script     []provider.Response
		wantReason string
		wantChecks int
	}{
		{name: "question", script: []provider.Response{{Text: "It is a zorp."}}, wantReason: "answered"},
		{name: "change", script: []provider.Response{writeCall(t, "1", "notes.zz", "hello\n"), {Text: "Done."}}, wantReason: "verified", wantChecks: 1},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			marks := filepath.Join(t.TempDir(), "checks")
			t.Setenv("MUXON_TEST_CHECKS", marks)
			checks := func() int {
				b, err := os.ReadFile(marks)
				if err != nil && !errors.Is(err, os.ErrNotExist) {
					t.Fatal(err)
				}
				return len(b)
			}
			calls := 0
			cfg := sessionConfig(t, t.TempDir(), watchedProvider{scripted.New(tt.script), func() {
				calls++
				if n := checks(); n != 0 {
					t.Errorf("the check ran %d times before model call %d, want 0", n, calls)
				}
			}})
			cfg.VerifyArgv = []string{os.Args[0], "-test.run=^TestCountedCheck$"}
			out, err := Run(context.Background(), cfg)
			if err != nil || out.Reason != tt.wantReason {
				t.Fatalf("Run() = %+v, %v, want %s", out, err, tt.wantReason)
			}
			if got := checks(); got != tt.wantChecks || calls != len(tt.script) {
				t.Errorf("%d checks and %d model calls, want %d and %d", got, calls, tt.wantChecks, len(tt.script))
			}
		})
	}
}
