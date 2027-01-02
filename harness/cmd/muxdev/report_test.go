package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"

	"github.com/angelrdavila/muxon/harness/internal/eval"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func writeJSON(t *testing.T, path string, value any) {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestEvalsRerunRepeatsOnlyFailedTasks(t *testing.T) {
	isolate(t)
	script := filepath.Join(t.TempDir(), "script.json")
	writeJSON(t, script, scripted.FixtureFix())
	t.Setenv("MUXON_SCRIPTED_PROVIDER_FILE", script)
	fixture := testutil.CopyFixture(t, "go-failing-test")
	taskDir := t.TempDir()
	for id, check := range map[string][]string{
		"good": {"go", "test", "."},
		"bad":  {"go", "test", "./missing"},
	} {
		writeJSON(t, filepath.Join(taskDir, id+".json"), eval.Task{
			ID: id, Prompt: "fix the failing test", Directory: fixture,
			Check: eval.Check{Cmd: check}, Areas: []eval.Area{eval.AreaEdit},
		})
	}
	outDir := t.TempDir()
	common := []string{"--tasks", filepath.Join(taskDir, "*.json"), "--budget-usd", "0", "--out", outDir}
	out, err := execute(append([]string{"evals", "run", "--provider", "deepinfra", "--model", "qwen4-35b", "--area", "edit"}, common...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"1 of 2 runs passed", "missed a hidden requirement: 1", "bad #1", "Run the 1 failed tasks again, 2 times each"} {
		if !strings.Contains(out, want) {
			t.Errorf("run output is missing %q:\n%s", want, out)
		}
	}
	first, err := eval.LoadRuns(outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	id := first[0].Header.RunID
	if saved, err := os.ReadFile(filepath.Join(first[0].Dir, "report.txt")); err != nil || !strings.Contains(string(saved), "bad #1") {
		t.Fatalf("saved report = %q, err %v", saved, err)
	}

	out, err = execute(append([]string{"evals", "rerun", id}, common...)...)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"0 of 2 runs passed", "COMPARED WITH " + id, "was 0 of 1, now 0 of 2  still fails"} {
		if !strings.Contains(out, want) {
			t.Errorf("rerun output is missing %q:\n%s", want, out)
		}
	}
	if strings.Contains(out, "good") {
		t.Errorf("rerun repeated a passed task:\n%s", out)
	}
}

func TestEvalsCheckShowRerunCompare(t *testing.T) {
	t.Chdir(filepath.Join("..", "..", ".."))
	isolate(t)
	script := filepath.Join(t.TempDir(), "script.json")
	t.Setenv("MUXON_SCRIPTED_PROVIDER_FILE", script)
	reply := func(text string) {
		args, err := json.Marshal(map[string]string{"summary": text})
		if err != nil {
			t.Fatal(err)
		}
		writeJSON(t, script, []provider.Response{{
			ToolCalls: []provider.ToolCall{{ID: "1", Name: "finish", Arguments: args}}, Reasoning: "I remember it.",
		}})
	}
	outDir := t.TempDir()
	run := func(args ...string) string {
		t.Helper()
		out, err := execute(append([]string{"evals"}, append(args, "--out", outDir)...)...)
		if err != nil {
			t.Fatalf("%v: %v\n%s", args, err, out)
		}
		return out
	}
	contains := func(out string, wants ...string) {
		t.Helper()
		for _, want := range wants {
			if !strings.Contains(out, want) {
				t.Errorf("output is missing %q:\n%s", want, out)
			}
		}
	}
	reply("Port 3000.")
	contains(run("check", "--provider", "deepinfra", "--model", "qwen4-35b", "--check", "history/one-fact", "--trials", "4", "--off", "compaction"),
		"0 of 4 runs passed", "history  0 of 4", "wrong answer: Port 3000.")
	first, err := eval.LoadRuns(outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	contains(run("show", "latest", "history/one-fact"), "Which port does our dev server use?", "[model thinks]\n  I remember it.", "Port 3000.", "FAILED")
	reply("Port 4173.")
	id := first[0].Header.RunID
	contains(run("rerun", id, "--all"), "4 of 4 runs passed", "was 0 of 4, now 4 of 4")
	contains(run("compare", id), "0 of 4  ->  4 of 4  better", "\nBETTER.")
	second, err := eval.LoadRuns(outDir, nil)
	if err != nil {
		t.Fatal(err)
	}
	if on, set := second[0].Header.Arms[0].Features["compaction"]; !set || on {
		t.Errorf("the rerun lost the settings of the first run: %+v", second[0].Header.Arms)
	}
}

func TestEvalsCheckList(t *testing.T) {
	t.Chdir(filepath.Join("..", "..", ".."))
	out, err := execute("evals", "check", "--list", "--section", "edit")
	if err != nil || !strings.Contains(out, "edit/second-match") || strings.Contains(out, "tools/") {
		t.Fatalf("list = %q, err %v", out, err)
	}
}

func TestEvalsTableAddsSavedRuns(t *testing.T) {
	isolate(t)
	source, err := filepath.Abs(filepath.Join("..", "..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	repo := t.TempDir()
	for _, dir := range []string{"small", "tasks", "checks"} {
		if err := os.CopyFS(filepath.Join(repo, "evals", dir), os.DirFS(filepath.Join(source, dir))); err != nil {
			t.Fatal(err)
		}
	}
	readme := filepath.Join(repo, "README.md")
	if err := os.WriteFile(readme, []byte("<!-- eval-results:start -->\n<!-- eval-results:end -->\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(repo)
	script := filepath.Join(t.TempDir(), "script.json")
	writeJSON(t, script, []provider.Response{{
		ToolCalls: []provider.ToolCall{{ID: "1", Name: "finish", Arguments: json.RawMessage(`{"summary":"Port 4173."}`)}},
	}})
	t.Setenv("MUXON_SCRIPTED_PROVIDER_FILE", script)
	outDir := t.TempDir()
	if out, err := execute("evals", "check", "--provider", "deepinfra", "--model", "qwen4-35b", "--check", "history/one-fact", "--trials", "2", "--out", outDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if _, err := os.Stat(filepath.Join("evals", "results.jsonl")); !os.IsNotExist(err) {
		t.Fatalf("a scripted run was recorded on its own: %v", err)
	}
	if out, err := execute("evals", "table", "latest", "--out", outDir); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	data, err := os.ReadFile(readme)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `| qwen4-35b | deepinfra | 100% (2/2)\* |`) {
		t.Errorf("README has no score:\n%s", data)
	}
}
