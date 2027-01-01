package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func testScoreboard(t *testing.T) Scoreboard {
	t.Helper()
	dir := t.TempDir()
	board := Scoreboard{Log: filepath.Join(dir, "results.jsonl"), Readme: filepath.Join(dir, "README.md")}
	for _, id := range []string{"edit/a", "edit/b", "search/a"} {
		section, _, _ := strings.Cut(id, "/")
		board.Checks = append(board.Checks, PreparedTask{Task: Task{ID: id, Prompt: "p", Small: &SmallCheck{Section: Section(section)}}})
	}
	board.Tasks = []PreparedTask{{Task: Task{ID: "job", Prompt: "p", Areas: []Area{AreaEdit, AreaVerify}}}}
	if err := os.WriteFile(board.Readme, []byte("before\n"+scoreStart+"\nold\n"+scoreEnd+"\nafter\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return board
}

func scoredRun(id string, day int, arm ModelSpec, tasks []PreparedTask, rewards map[string][]int) RunRecord {
	run := RunRecord{Header: RunHeader{
		RunID: id, StartedAt: time.Date(2026, 1, day, 0, 0, 0, 0, time.UTC), HarnessSHA: "0123456789", Arms: []ModelSpec{arm},
	}}
	for _, task := range tasks {
		run.Header.Tasks = append(run.Header.Tasks, TaskIdentity{
			TaskID: task.Task.ID, TaskHash: TaskContentHash(task.Task), GraderHash: GraderContentHash(task.Task, task.TaskDir),
		})
		for _, reward := range rewards[task.Task.ID] {
			run.Rows = append(run.Rows, ResultRow{
				TaskID: task.Task.ID, ArmID: arm.effectiveArmID(), ModelID: arm.ModelID, Provider: "some-host",
				Reward: reward, CostUSD: 0.01, Outcome: OutcomeUnsolved,
			})
		}
	}
	return run
}

func recordScores(t *testing.T, board Scoreboard, runs ...RunRecord) string {
	t.Helper()
	if err := board.Record(runs); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(board.Readme)
	if err != nil {
		t.Fatal(err)
	}
	return string(data)
}

func wantLine(t *testing.T, text, want string) {
	t.Helper()
	if !strings.Contains(text, want+"\n") {
		t.Errorf("README is missing %q:\n%s", want, text)
	}
}

func TestScoreboardKeepsNewestScorePerTask(t *testing.T) {
	t.Parallel()
	board := testScoreboard(t)
	arm := ModelSpec{ModelID: "never-listed-model"}
	readme := recordScores(t, board,
		scoredRun("new", 2, arm, board.Checks, map[string][]int{"edit/a": {1, 1}}),
		scoredRun("old", 1, arm, board.Checks, map[string][]int{"edit/a": {0, 0}, "edit/b": {1, 0}}),
	)
	wantLine(t, readme, `| never-listed-model | some-host | 75% (3/4)\* | 75% (3/4) | – | – | – | – | – | – | $0.0100 | 2026-01-02 | 0123456 |`)
	if !strings.HasPrefix(readme, "before\n") || !strings.HasSuffix(readme, "\nafter\n") || strings.Contains(readme, "old\n") {
		t.Errorf("text around the table changed:\n%s", readme)
	}
	readme = recordScores(t, board, scoredRun("job", 3, arm, board.Tasks, map[string][]int{"job": {1}}))
	wantLine(t, readme, `| never-listed-model | some-host | 100% (1/1) | 100% (1/1) | – | – | 100% (1/1) | $0.0100 | 2026-01-03 | 0123456 |`)
}

func TestScoreboardRecordsARunOnce(t *testing.T) {
	t.Parallel()
	board := testScoreboard(t)
	run := scoredRun("r", 1, ModelSpec{ModelID: "m"}, board.Checks, map[string][]int{"edit/a": {1}})
	first := recordScores(t, board, run)
	if second := recordScores(t, board, run); second != first {
		t.Errorf("table changed:\n%s", second)
	}
	entries, err := board.load()
	if err != nil || len(entries) != 1 {
		t.Fatalf("entries = %+v, err %v", entries, err)
	}
}

func TestScoreboardLeavesOutMisleadingScores(t *testing.T) {
	t.Parallel()
	board := testScoreboard(t)
	arm := ModelSpec{ModelID: "m"}
	pass := map[string][]int{"edit/a": {1}}
	failedOnly := scoredRun("failed-only", 1, arm, board.Checks, pass)
	failedOnly.Header.Rerun = &RerunOf{}
	edited := scoredRun("edited", 2, arm, board.Checks, pass)
	edited.Header.Tasks[0].TaskHash = "older"
	broken := scoredRun("broken", 3, arm, board.Checks, pass)
	broken.Rows[0].Outcome = OutcomeProviderError
	if readme := recordScores(t, board, failedOnly, edited, broken); strings.Contains(readme, "| m |") {
		t.Errorf("table has a misleading score:\n%s", readme)
	}
	entries, err := board.load()
	if err != nil || len(entries) != 2 {
		t.Errorf("log should keep the rerun and the older version: %+v, err %v", entries, err)
	}
}

func TestScoreboardSeparatesSettings(t *testing.T) {
	t.Parallel()
	board := testScoreboard(t)
	plain := ModelSpec{ModelID: "a|b"}
	changed := ModelSpec{ModelID: "a|b", Overrides: map[string]string{"x": "y"}, Features: map[string]bool{"z": false}}
	run := scoredRun("r", 1, plain, board.Checks, map[string][]int{"search/a": {0}})
	other := scoredRun("r", 1, changed, board.Checks, map[string][]int{"search/a": {1}})
	run.Header.Arms = append(run.Header.Arms, changed)
	run.Rows = append(run.Rows, other.Rows...)
	readme := recordScores(t, board, run)
	for _, want := range []string{`| a\|b | some-host | 0% (0/1)\* |`, `| a\|b (x=y, z off) | some-host | 100% (1/1)\* |`} {
		if !strings.Contains(readme, want) {
			t.Errorf("README is missing %q:\n%s", want, readme)
		}
	}
}

func TestScoreboardNeedsMarkers(t *testing.T) {
	t.Parallel()
	board := testScoreboard(t)
	if err := os.WriteFile(board.Readme, []byte("no table"), 0o600); err != nil {
		t.Fatal(err)
	}
	run := scoredRun("r", 1, ModelSpec{ModelID: "m"}, board.Checks, map[string][]int{"edit/a": {1}})
	if err := board.Record([]RunRecord{run}); err == nil || !strings.Contains(err.Error(), scoreStart) {
		t.Fatalf("error = %v, want the missing marker", err)
	}
	if _, err := os.Stat(board.Log); !os.IsNotExist(err) {
		t.Errorf("log was written: %v", err)
	}
}
