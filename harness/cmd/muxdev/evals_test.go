package main

import (
	"bytes"
	"encoding/json"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/eval"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func isolate(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("MUXON_OPENCODE_AUTH", filepath.Join(home, "auth.json"))
	t.Setenv("MUXON_SCRIPTED_PROVIDER_FILE", "")
	t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
	for _, name := range []string{"ANTHROPIC_API_KEY", "DEEPINFRA_API_KEY", "OPENCODE_API_KEY"} {
		t.Setenv(name, "")
	}
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
}

func execute(args ...string) (string, error) {
	var out bytes.Buffer
	root := newRootCmd()
	root.PersistentPreRunE = nil
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

func TestEvalsRunFailsBeforeAnyTrial(t *testing.T) {
	tests := []struct {
		name string
		args []string
		want string
	}{
		{name: "no provider", want: `"provider" not set`},
		{name: "unknown provider", args: []string{"--provider", "acme", "--model", "x"}, want: "unknown provider"},
		{name: "no model", args: []string{"--provider", "anthropic"}, want: "claude-haiku-5-5"},
		{name: "no key", args: []string{"--provider", "anthropic", "--model", "claude-haiku-5-5"}, want: "set ANTHROPIC_API_KEY"},
		{name: "negative budget", args: []string{"--provider", "anthropic", "--model", "claude-haiku-5-5", "--budget-usd", "-1"}, want: "must not be negative"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			isolate(t)
			outDir := filepath.Join(t.TempDir(), "eval")
			_, err := execute(append([]string{"evals", "run", "--out", outDir}, tt.args...)...)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("error = %v, want %q", err, tt.want)
			}
			if _, err := os.Stat(outDir); !os.IsNotExist(err) {
				t.Fatalf("results directory exists: %v", err)
			}
		})
	}
}

func TestEvalsRunScoresScriptedModel(t *testing.T) {
	isolate(t)
	script, err := json.Marshal(scripted.FixtureFix())
	if err != nil {
		t.Fatal(err)
	}
	scriptPath := filepath.Join(t.TempDir(), "script.json")
	if err := os.WriteFile(scriptPath, script, 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("MUXON_SCRIPTED_PROVIDER_FILE", scriptPath)
	task, err := json.Marshal(eval.Task{
		ID: "sum-001", Prompt: "fix the failing test", Directory: testutil.CopyFixture(t, "go-failing-test"),
		Check: eval.Check{Cmd: []string{"go", "test", "."}},
	})
	if err != nil {
		t.Fatal(err)
	}
	taskPath := filepath.Join(t.TempDir(), "sum.json")
	if err := os.WriteFile(taskPath, task, 0o600); err != nil {
		t.Fatal(err)
	}
	outDir := t.TempDir()
	out, err := execute(
		"evals", "run", "--provider", "anthropic", "--model", "claude-haiku-5-5",
		"--tasks", taskPath,
		"--budget-usd", "0", "--out", outDir,
	)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	runID, err := eval.LatestRunID(outDir)
	if err != nil {
		t.Fatal(err)
	}
	rows, err := eval.LoadResults(filepath.Join(outDir, "runs", runID, "results.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].Outcome != eval.OutcomeSolved || rows[0].ModelID != "claude-haiku-5-5" || rows[0].Provider != "anthropic" {
		t.Fatalf("rows = %+v", rows)
	}
}

func TestEvalsModelsShowsKeyStatusNotValue(t *testing.T) {
	isolate(t)
	t.Setenv("ANTHROPIC_API_KEY", "private-value")
	out, err := execute("evals", "models")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "private-value") {
		t.Fatalf("output leaks the key:\n%s", out)
	}
	for _, want := range []string{"claude-haiku-5-5", "found", "qwen3-9b", "set DEEPINFRA_API_KEY", "opencode-go-kimi"} {
		if !strings.Contains(out, want) {
			t.Errorf("output is missing %q:\n%s", want, out)
		}
	}
}

func TestEvalsRunRejectsUnknownTask(t *testing.T) {
	isolate(t)
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	outDir := filepath.Join(t.TempDir(), "eval")
	_, err := execute(
		"evals", "run", "--provider", "anthropic", "--model", "claude-haiku-5-5", "--out", outDir,
		"--tasks", filepath.Join("..", "..", "..", "evals", "tasks", "*.json"), "--task", "nope",
	)
	if err == nil || !strings.Contains(err.Error(), `no task has id "nope"`) {
		t.Fatalf("error = %v, want an unknown task error", err)
	}
	if _, err := os.Stat(outDir); !os.IsNotExist(err) {
		t.Fatalf("results directory exists: %v", err)
	}
}
