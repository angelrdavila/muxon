package director

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/toolcall"
)

func manifestWithParallel(t *testing.T, on bool) *config.Manifest {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	worker.Capabilities.ParallelToolCalls = on
	worker.Capabilities.ToolProtocol = "native"
	return manifest
}

func readCall(id, path string) provider.ToolCall {
	args, _ := json.Marshal(map[string]any{"path": path, "start_line": 1, "end_line": 2})
	return provider.ToolCall{ID: id, Name: "read", Arguments: args}
}

func runBatch(t *testing.T, parallel bool, allTools bool, script []provider.Response) (Outcome, string) {
	t.Helper()
	dir := testutil.CopyFixture(t, "go-failing-test")
	trace := filepath.Join(t.TempDir(), "t.jsonl")
	out, err := Run(context.Background(), Config{
		Goal: "look around", Workspace: dir, Trusted: true, Interactive: true,
		RegisterAllTools: allTools, MuxonVersion: "t",
		Provider:  scripted.New(script),
		Manifest:  manifestWithParallel(t, parallel),
		TracePath: trace,
		MaxRounds: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	return out, trace
}

func TestBatchOfReadsIsOneRound(t *testing.T) {
	t.Parallel()
	out, trace := runBatch(t, true, false, []provider.Response{
		{ToolCalls: []provider.ToolCall{
			readCall("1", "sum.go"),
			readCall("2", "sum_test.go"),
			readCall("3", "go.mod"),
		}, FinishReason: "tool_calls"},
		{Text: "Three files, one turn."},
	})
	if out.State != StateDone || out.Reason != "answered" {
		t.Fatalf("outcome %+v", out)
	}
	joined := historyText(out.History)
	for _, want := range []string{"sum.go", "sum_test.go", "go.mod"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("history missing %s: %s", want, joined)
		}
	}
	if strings.Contains(joined, "Emit one valid tool call") || strings.Contains(joined, "Emit at most") {
		t.Fatalf("batch took a repair turn: %s", joined)
	}
	if rounds := toolRoundsInTrace(t, trace); rounds != 1 {
		t.Fatalf("tool_rounds = %d, want 1", rounds)
	}
}

func TestFinishEndsBatch(t *testing.T) {
	t.Parallel()
	finishArgs, _ := json.Marshal(map[string]string{"summary": "nothing to change"})
	out, _ := runBatch(t, true, false, []provider.Response{{
		ToolCalls: []provider.ToolCall{
			{ID: "1", Name: "finish", Arguments: finishArgs},
			readCall("2", "sum.go"),
		},
		FinishReason: "tool_calls",
	}})
	if out.State != StateDone {
		t.Fatalf("outcome %+v", out)
	}
	joined := historyText(out.History)
	if !strings.Contains(joined, "not run: finish was called earlier in this batch") {
		t.Fatalf("later call was run: %s", joined)
	}
}

func TestFailedFinishDoesNotEndGoal(t *testing.T) {
	t.Parallel()
	todoArgs, _ := json.Marshal(map[string]string{"action": "add", "text": "left"})
	finishArgs, _ := json.Marshal(map[string]string{"summary": "done"})
	out, _ := runBatch(t, true, true, []provider.Response{
		{ToolCalls: []provider.ToolCall{
			{ID: "1", Name: "todo", Arguments: todoArgs},
			{ID: "2", Name: "finish", Arguments: finishArgs},
		}, FinishReason: "tool_calls"},
		{Text: "Todos are still open."},
	})
	if out.Reason != "answered" {
		t.Fatalf("outcome %+v", out)
	}
	joined := historyText(out.History)
	if !strings.Contains(joined, "open todo items remain") {
		t.Fatalf("finish failure missing: %s", joined)
	}
}

func TestMultipleCallsRunWhenParallelOff(t *testing.T) {
	t.Parallel()
	out, trace := runBatch(t, false, false, []provider.Response{
		{ToolCalls: []provider.ToolCall{
			readCall("1", "sum.go"),
			readCall("2", "sum_test.go"),
		}, FinishReason: "tool_calls"},
		{Text: "Both read."},
	})
	if out.Reason != "answered" {
		t.Fatalf("outcome %+v", out)
	}
	joined := historyText(out.History)
	if strings.Count(joined, "<tool_result") != 2 || strings.Contains(joined, "Tool call schema error") {
		t.Fatalf("want two results and no repair turn: %s", joined)
	}
	if rounds := toolRoundsInTrace(t, trace); rounds != 1 {
		t.Fatalf("tool_rounds = %d, want 1", rounds)
	}
}

func TestCallsOverBatchLimitAreReportedNotRun(t *testing.T) {
	t.Parallel()
	var batch []provider.ToolCall
	for i := range toolcall.MaxBatchCalls + 2 {
		batch = append(batch, readCall(strconv.Itoa(i), "sum.go"))
	}
	out, _ := runBatch(t, true, false, []provider.Response{
		{ToolCalls: batch, FinishReason: "tool_calls"},
		{Text: "Enough."},
	})
	if out.Reason != "answered" {
		t.Fatalf("outcome %+v", out)
	}
	results, skipped := 0, 0
	for _, msg := range out.History {
		if msg.Role != "tool" {
			continue
		}
		results++
		if strings.Contains(msg.Content, "not run: at most 8 tool calls run per turn") {
			skipped++
		}
	}
	if results != len(batch) || skipped != 2 {
		t.Fatalf("results = %d, skipped = %d, want %d and 2", results, skipped, len(batch))
	}
}

func toolRoundsInTrace(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, line := range strings.Split(string(data), "\n") {
		if !strings.Contains(line, `"session.end"`) {
			continue
		}
		var ev struct {
			ToolRounds int `json:"tool_rounds"`
		}
		if err := json.Unmarshal([]byte(line), &ev); err != nil {
			t.Fatal(err)
		}
		return ev.ToolRounds
	}
	t.Fatal("session.end missing")
	return 0
}

func TestListRunsInSession(t *testing.T) {
	t.Parallel()
	out, _ := runBatch(t, true, true, []provider.Response{
		{ToolCalls: []provider.ToolCall{
			{ID: "1", Name: "list", Arguments: json.RawMessage(`{}`)},
		}, FinishReason: "tool_calls"},
		{Text: "Listed."},
	})
	joined := historyText(out.History)
	if strings.Contains(joined, "not allowed") || !strings.Contains(joined, "sum_test.go") {
		t.Fatalf("list did not run: %s", joined)
	}
}
