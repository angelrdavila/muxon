package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/eval"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

func TestEvalBasketLiveRequiresGradingImage(t *testing.T) {
	t.Parallel()
	taskPath := filepath.Join(t.TempDir(), "task.json")
	if err := os.WriteFile(taskPath, []byte(`{"id":"t","prompt":"p","fixture":"go-failing-test"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := evalBasketCmd.Flags().Set("tasks", taskPath); err != nil {
		t.Fatal(err)
	}
	if err := evalBasketCmd.Flags().Set("live", "true"); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = evalBasketCmd.Flags().Set("tasks", "")
		_ = evalBasketCmd.Flags().Set("live", "false")
	})
	err := evalBasketCmd.RunE(evalBasketCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "--live requires --grading-image") {
		t.Fatalf("basket error = %v, want missing grading image rejection", err)
	}
}

func TestEvalReadinessRequiresImage(t *testing.T) {
	t.Parallel()
	err := evalReadinessCmd.RunE(evalReadinessCmd, nil)
	if err == nil || !strings.Contains(err.Error(), "--image is required") {
		t.Fatalf("readiness error = %v, want missing image rejection", err)
	}
}

func TestEvalRunWritesReward(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	results := filepath.Join(t.TempDir(), "results.jsonl")
	task := eval.Task{
		ID:      "fix-test-001",
		Prompt:  "fix the failing test",
		Fixture: "go-failing-test",
		Check:   eval.Check{Cmd: []string{"go", "test", "."}},
	}
	res, err := eval.RunTrial(context.Background(), task, eval.TrialOptions{
		Provider:    scripted.New(scripted.FixtureFix()),
		Trusted:     true,
		ResultsPath: results,
		Timeout:     0,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Outcome.State != director.StateDone {
		t.Fatalf("%+v", res.Outcome)
	}
	if res.Row.Reward != 1 {
		t.Fatalf("%+v", res.Row)
	}
	data, err := os.ReadFile(results)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"reward":1`) {
		t.Fatalf("%s", data)
	}
	rows, err := eval.LoadResults(results)
	if err != nil {
		t.Fatal(err)
	}
	report := eval.FormatReport(rows)
	if !strings.Contains(report, "pass rate        1.000") {
		t.Fatalf("%s", report)
	}
}
