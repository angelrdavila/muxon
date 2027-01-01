package eval

import (
	"math"
	"strings"
	"testing"
)

func savedRun(id string, passes map[string][]int) RunRecord {
	run := RunRecord{Header: RunHeader{RunID: id, HarnessSHA: "abcdef012345"}}
	for task, rewards := range passes {
		run.Header.Tasks = append(run.Header.Tasks, TaskIdentity{TaskID: task, TaskHash: "v1", GraderHash: "g1"})
		for i, reward := range rewards {
			row := ResultRow{TaskID: task, Trial: i + 1, Reward: reward, ModelID: "m", Outcome: OutcomeUnsolved, Attempted: true, CostUSD: 0.01}
			if reward == 1 {
				row.Outcome = OutcomeSolved
			}
			run.Rows = append(run.Rows, row)
		}
	}
	return run
}

func TestFormatComparison(t *testing.T) {
	t.Parallel()
	none, all := []int{0, 0, 0, 0, 0}, []int{1, 1, 1, 1, 1}
	cases := []struct {
		name          string
		before, after map[string][]int
		want          string
	}{
		{"clear gain", map[string][]int{"a": none, "b": none}, map[string][]int{"a": all, "b": all}, "\nBETTER."},
		{"clear loss", map[string][]int{"a": all, "b": all}, map[string][]int{"a": none, "b": none}, "\nWORSE."},
		{"small gain", map[string][]int{"a": {0, 1, 0}, "b": all}, map[string][]int{"a": {1, 1, 0}, "b": all}, "\nCAN'T TELL."},
		{"no change", map[string][]int{"a": all}, map[string][]int{"a": all}, "\nCAN'T TELL."},
		{"other trial count", map[string][]int{"a": {0}}, map[string][]int{"a": all}, "0 of 1  ->  5 of 5  better"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := FormatComparison([]RunRecord{savedRun("one", tc.before)}, []RunRecord{savedRun("two", tc.after)})
			if err != nil {
				t.Fatal(err)
			}
			if !strings.Contains(got, tc.want) {
				t.Errorf("missing %q:\n%s", tc.want, got)
			}
		})
	}
}

func TestFormatComparisonLeavesOutWhatIsNotComparable(t *testing.T) {
	t.Parallel()
	before := savedRun("one", map[string][]int{"same": {1, 1}, "edited": {1}, "gone": {1}})
	after := savedRun("two", map[string][]int{"same": {1, 0}, "edited": {0}})
	for i := range after.Header.Tasks {
		if after.Header.Tasks[i].TaskID == "edited" {
			after.Header.Tasks[i].TaskHash = "v2"
		}
	}
	for i := range after.Rows {
		if after.Rows[i].TaskID == "same" && after.Rows[i].Reward == 0 {
			after.Rows[i].Outcome = OutcomeProviderError
		}
	}
	after.Header.Rerun = &RerunOf{}
	got, err := FormatComparison([]RunRecord{before}, []RunRecord{after})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{
		"2 of 2  ->  1 of 1", "1 runs left out", "ran on one side only: gone", "changed between the runs: edited", "overstates the gain",
	} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q:\n%s", want, got)
		}
	}
	if _, err := FormatComparison([]RunRecord{before}, []RunRecord{savedRun("three", map[string][]int{"new": {1}})}); err == nil {
		t.Error("compared runs without a common task")
	}
}

func TestLuckChance(t *testing.T) {
	t.Parallel()
	task := func(before, after int) comparedTask {
		return comparedTask{before: TaskTally{Passed: before, Trials: 30}, after: TaskTally{Passed: after, Trials: 30}}
	}
	for _, tc := range []struct {
		task comparedTask
		want float64
	}{
		{task(17, 22), 0.2789},
		{task(5, 17), 0.0029},
		{task(30, 30), 1},
	} {
		if got := luckChance([]comparedTask{tc.task}); math.Abs(got-tc.want) > 0.001 {
			t.Errorf("%d -> %d: p = %.4f, want %.4f", tc.task.before.Passed, tc.task.after.Passed, got, tc.want)
		}
	}
}
