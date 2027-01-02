package eval

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/toolcall"
)

func toolEvents(name string, ok bool, times int) []observability.Event {
	var events []observability.Event
	for range times {
		result := observability.ToolResultEvent(name, 1, ok, "", 0)
		if !ok {
			result.Output = "<tool_result tool=\"" + name + "\" trust=\"workspace\">\nsearch text not found\n</tool_result>"
		}
		events = append(events, observability.ToolCallEvent(name, 1), result)
	}
	return events
}

func endEvent(reason string, rounds int) observability.Event {
	return observability.SessionEndEvent("failed", reason, observability.UsageTotals{}, rounds, 0, 0, 0, 0)
}

func TestDiagnose(t *testing.T) {
	t.Parallel()
	join := func(parts ...[]observability.Event) []observability.Event {
		var all []observability.Event
		for _, part := range parts {
			all = append(all, part...)
		}
		return all
	}
	end := func(reason string) []observability.Event { return []observability.Event{endEvent(reason, 9)} }
	loop := func(pattern string) []observability.Event {
		return []observability.Event{{Type: "loop.detected", Reason: pattern}}
	}
	tests := []struct {
		name   string
		row    ResultRow
		events []observability.Event
		log    string
		want   Cause
		where  string
	}{
		{
			name: "patches rejected in a loop", row: ResultRow{Outcome: OutcomeAgentLimit},
			events: join(toolEvents("patch", false, 2), loop("patch_thrash"), end("loop_detected")), want: CauseEditTool, where: "2 of 2 patches rejected",
		},
		{
			name: "patches rejected until the limit", row: ResultRow{Outcome: OutcomeAgentLimit},
			events: join(toolEvents("patch", false, 4), toolEvents("write", true, 3), end("tool_rounds_exhausted")), want: CauseEditTool, where: "4 of 4 patches rejected",
		},
		{
			name: "edits mostly worked until the limit", row: ResultRow{Outcome: OutcomeAgentLimit},
			events: join(toolEvents("patch", false, 3), toolEvents("write", true, 8), end("tool_rounds_exhausted")), want: CauseRounds, where: "last call write (ok)",
		},
		{
			name: "same read again", row: ResultRow{Outcome: OutcomeAgentLimit},
			events: join(toolEvents("read", true, 3), loop("reread"), end("loop_detected")), want: CauseLoop, where: "reread; round 9",
		},
		{
			name: "stopped calling tools", row: ResultRow{Outcome: OutcomeRuntimeError, Reason: toolcall.ErrNoToolCalls.Error()},
			events: join(toolEvents("read", true, 1), end("tool_parse_exhausted")), want: CauseGaveUp, where: "stopped calling tools",
		},
		{
			name: "finished without an edit", row: ResultRow{Outcome: OutcomeUnsolved},
			events: join(toolEvents("read", true, 2), end("no_changes")), want: CauseGaveUp, where: "without changing a file",
		},
		{
			name: "edited but never verified", row: ResultRow{Outcome: OutcomeUnsolved},
			events: join(toolEvents("write", true, 1), end("no_changes")), log: "--- FAIL: TestA (0.00s)\n", want: CauseUntested, where: "TestA",
		},
		{
			name: "hidden check", row: ResultRow{Outcome: OutcomeUnsolved},
			events: end("verified"), log: "--- FAIL: TestA (0.00s)\n    --- FAIL: TestA/sub (0.00s)\n--- FAIL: TestB (0.00s)\n--- FAIL: TestC (0.00s)\n", want: CauseHiddenCheck, where: "TestA/sub, TestB and 1 more",
		},
		{
			name: "hidden python check", row: ResultRow{Outcome: OutcomeUnsolved},
			events: end("verified"), log: "FAIL: test_trim (grader.Hidden) [a]\nFAIL: test_trim (grader.Hidden) [b]\n", want: CauseHiddenCheck, where: "test_trim",
		},
		{name: "visible tests", row: ResultRow{Outcome: OutcomeAgentLimit}, events: end("verify_exhausted"), want: CauseVisibleTests, where: "round 9"},
		{name: "timeout", row: ResultRow{Outcome: OutcomeTimeout, Reason: "timeout"}, events: end("model_error"), want: CauseTimeout, where: "round 9"},
		{name: "provider", row: ResultRow{Outcome: OutcomeProviderError, Reason: "HTTP 503\nbody"}, want: CauseProvider, where: "HTTP 503"},
		{name: "grader", row: ResultRow{Outcome: OutcomeGraderInvalid, GraderError: "grader timeout"}, want: CauseGrader, where: "grader timeout"},
		{
			name: "tool crash", row: ResultRow{Outcome: OutcomeRuntimeError, Reason: "disk full"},
			events: join(toolEvents("write", false, 1), end("tool_error")), want: CauseToolCrash, where: "write: disk full",
		},
		{name: "unknown reason", row: ResultRow{Outcome: OutcomeRuntimeError, Reason: "copy fixture"}, want: CauseHarness, where: "copy fixture"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := diagnose(tt.row, summarizeTrace(tt.events), tt.log)
			if got.Cause != tt.want || !strings.Contains(got.Where, tt.where) {
				t.Fatalf("diagnose = %+v, want cause %q and where %q", got, tt.want, tt.where)
			}
		})
	}
}

func TestSummarizeTraceReadsUnnamedResults(t *testing.T) {
	t.Parallel()
	s := summarizeTrace([]observability.Event{
		{Type: "tool.call", Name: "list"},
		{Type: "tool.result"},
		{Type: "tool.call", Name: "read"},
		{Type: "tool.result", OK: true},
	})
	if s.tools["list"].failed != 1 || s.tools["read"].failed != 0 || !s.lastOK {
		t.Fatalf("summary = %+v", s)
	}
}

func saveRun(t *testing.T, root, id string, header RunHeader, rows []ResultRow, traces map[string][]observability.Event) RunRecord {
	t.Helper()
	dir := filepath.Join(root, "runs", id)
	header.RunID = id
	for i := range rows {
		rows[i].CellID = MakeCellID(id, "m", rows[i].TaskID, rows[i].Trial)
		rows[i].ModelID = "m"
		rows[i].ArtifactDir = `elsewhere\artifacts\` + evalArtifactName(rows[i].CellID)
		if err := AppendResult(filepath.Join(dir, "results.jsonl"), rows[i]); err != nil {
			t.Fatal(err)
		}
		cell := filepath.Join(dir, "artifacts", evalArtifactName(rows[i].CellID))
		if err := os.MkdirAll(cell, 0o750); err != nil {
			t.Fatal(err)
		}
		w, err := observability.NewWriter(filepath.Join(cell, "trace.jsonl"))
		if err != nil {
			t.Fatal(err)
		}
		for _, ev := range traces[rows[i].TaskID] {
			if err := w.Append(ev); err != nil {
				t.Fatal(err)
			}
		}
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := WriteRunHeader(filepath.Join(dir, "run.json"), header); err != nil {
		t.Fatal(err)
	}
	return RunRecord{Dir: dir, Header: header, Rows: rows}
}

func TestFailureReport(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	header := RunHeader{Tasks: []TaskIdentity{{TaskID: "a", Areas: []Area{AreaEdit}}, {TaskID: "b", Areas: []Area{AreaEdit, AreaSearch}}}}
	saveRun(t, root, "one", header, []ResultRow{
		{TaskID: "a", Trial: 1, Attempted: true, Outcome: OutcomeAgentLimit, CostUSD: 0.10},
		{TaskID: "b", Trial: 1, Attempted: true, Outcome: OutcomeSolved, Reward: 1, CostUSD: 0.05},
		{TaskID: "c", Trial: 1, Outcome: OutcomeBudgetStopped, Reason: "budget"},
	}, map[string][]observability.Event{
		"a": append(toolEvents("patch", false, 3), endEvent("tool_rounds_exhausted", 40)),
	})
	saveRun(t, root, "two", RunHeader{Rerun: &RerunOf{RunIDs: []string{"one"}, Before: []TaskTally{{TaskID: "a", Trials: 1}}}}, []ResultRow{
		{TaskID: "a", Trial: 1, Attempted: true, Outcome: OutcomeSolved, Reward: 1},
	}, nil)

	runs, err := LoadRuns(root, []string{"one", "two"})
	if err != nil {
		t.Fatal(err)
	}
	nested, err := LoadRuns("nowhere", []string{root})
	if err != nil || len(nested) != 2 {
		t.Fatalf("LoadRuns by path = %d runs, err %v", len(nested), err)
	}
	text := FormatFailureReport(runs)
	for _, want := range []string{
		"2 of 3 runs passed  m  $0.15",
		"1 more did not finish",
		"edit tool broke: 1",
		"a #1  round 40; 3 of 3 patches rejected; last call patch (failed)",
		"3 of 3  mostly: search text not found (3)",
		"edit       1 of 2",
		"search     1 of 1",
		"was 0 of 1, now 1 of 1  passes now",
	} {
		if !strings.Contains(text, want) {
			t.Errorf("report is missing %q:\n%s", want, text)
		}
	}
	want := []TaskTally{{TaskID: "a", Passed: 1, Trials: 2, CostUSD: 0.10}}
	if diff := cmp.Diff(want, FailedTasks(runs)); diff != "" {
		t.Errorf("FailedTasks (-want +got):\n%s", diff)
	}
	if _, err := LoadRuns(root, []string{"three"}); err == nil || !strings.Contains(err.Error(), "run three: not found") {
		t.Errorf("missing run error = %v", err)
	}
}
