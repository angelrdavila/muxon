package director

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/toolcall"
)

func TestRepairThenSucceeds(t *testing.T) {
	t.Parallel()
	dir := testutil.CopyFixture(t, "go-failing-test")
	readArgs, _ := json.Marshal(map[string]interface{}{"path": "sum.go", "start_line": 1, "end_line": 10})
	patchArgs, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{{"search": "return a - b", "replace": "return a + b"}},
	})
	finishArgs, _ := json.Marshal(map[string]string{"summary": "ok"})
	script := []provider.Response{
		{Text: "no native call"},
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "read", Arguments: readArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "2", Name: "patch", Arguments: patchArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "3", Name: "finish", Arguments: finishArgs}}, FinishReason: "tool_calls"},
	}
	manifest, _ := config.LoadEmbeddedManifest()
	out, err := Run(context.Background(), Config{
		Goal: "fix", Workspace: dir, Trusted: true, MuxonVersion: "t",
		Provider: scripted.New(script), Manifest: manifest,
		TracePath: filepath.Join(t.TempDir(), "t.jsonl"), MaxRounds: 20,
	})
	if err != nil {
		t.Fatal(err)
	}
	if out.State != StateDone {
		t.Fatalf("%+v", out)
	}
}

func TestMalformedCallIsRepaired(t *testing.T) {
	t.Parallel()
	if !repairableToolErr(fmt.Errorf("fill arguments: %w", toolcall.ErrMalformed)) {
		t.Error("a malformed tool call gets no second try")
	}
}

func TestInvalidArgumentsAreStillStored(t *testing.T) {
	t.Parallel()
	calls := []provider.ToolCall{{Name: "read", Arguments: json.RawMessage(`{"path": broken`)}}
	raw, err := json.Marshal(storableCalls(calls))
	if err != nil || !strings.Contains(string(raw), "broken") {
		t.Fatalf("stored = %s, err %v", raw, err)
	}
	if string(calls[0].Arguments) != `{"path": broken` {
		t.Error("changed the call itself")
	}
}
