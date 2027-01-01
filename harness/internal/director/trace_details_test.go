package director

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestTraceToolDetails(t *testing.T) {
	const secret = "sk-abcdefghijklmnop"
	for _, details := range []bool{false, true} {
		t.Setenv("MUXON_HOME", t.TempDir())
		args, err := json.Marshal(map[string]string{"path": "missing-" + secret + ".go"})
		if err != nil {
			t.Fatal(err)
		}
		script := append([]provider.Response{{
			ToolCalls: []provider.ToolCall{{ID: "0", Name: "read", Arguments: args}}, FinishReason: "tool_calls",
		}}, scripted.FixtureFix()...)
		tracePath := filepath.Join(t.TempDir(), "trace.jsonl")
		_, err = Run(context.Background(), Config{
			Goal: "fix the failing test", Workspace: testutil.CopyFixture(t, "go-failing-test"), Trusted: true,
			Provider: scripted.New(script), TracePath: tracePath, TraceToolDetails: details,
		})
		if err != nil {
			t.Fatal(err)
		}
		events, err := observability.ReadTrace(tracePath)
		if err != nil {
			t.Fatal(err)
		}
		var call, result, end observability.Event
		for _, ev := range events {
			switch {
			case ev.Type == "tool.call" && call.Type == "":
				call = ev
			case ev.Type == "tool.result" && result.Type == "":
				result = ev
			case ev.Type == "session.end":
				end = ev
			}
		}
		if call.Name != "read" || call.Round != 1 || result.Name != "read" || result.Round != 1 || result.OK {
			t.Fatalf("details %t: call %+v, result %+v", details, call, result)
		}
		if end.State != StateDone {
			t.Errorf("details %t: session.end state = %q, want %q", details, end.State, StateDone)
		}
		if got := call.Arguments != "" && result.Output != ""; got != details {
			t.Errorf("details %t: arguments %q, output %q", details, call.Arguments, result.Output)
		}
		if strings.Contains(call.Arguments+result.Output, secret) {
			t.Errorf("trace leaks a secret: %q %q", call.Arguments, result.Output)
		}
	}
}
