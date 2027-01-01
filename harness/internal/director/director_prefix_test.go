package director

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestEditKeepsSystemPrompt(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	dir := testutil.CopyFixture(t, "go-failing-test")
	patch, err := json.Marshal(map[string]any{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{{"search": "func Sum(", "replace": "func Added() {}\n\nfunc Sum("}},
	})
	if err != nil {
		t.Fatal(err)
	}
	run := func(script []provider.Response) []provider.Request {
		t.Helper()
		model := scripted.New(script)
		_, err := Run(context.Background(), Config{
			Goal: "look around", Workspace: dir, Trusted: true, Interactive: true, MuxonVersion: "t",
			Provider: model, Manifest: manifestWithParallel(t, false), EditFormat: "search_replace",
			TracePath: filepath.Join(t.TempDir(), "t.jsonl"), MaxRounds: 5, VerifyArgv: []string{"go", "version"},
		})
		if err != nil {
			t.Fatal(err)
		}
		return model.Requests()
	}

	reqs := run([]provider.Response{
		{ToolCalls: []provider.ToolCall{readCall("1", "sum.go")}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "2", Name: "patch", Arguments: patch}}, FinishReason: "tool_calls"},
		{Text: "Added a function."},
	})
	edited, err := os.ReadFile(filepath.Join(dir, "sum.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(edited), "func Added()") || len(reqs) < 3 {
		t.Fatalf("the edit did not happen in %d requests: %s", len(reqs), edited)
	}
	first := reqs[0].Messages[0].Content
	if !strings.Contains(first, "sum.go:Sum:") {
		t.Fatalf("system prompt has no symbols: %s", first)
	}
	for i, req := range reqs {
		if req.Messages[0].Content != first {
			t.Errorf("request %d has a different system prompt:\n%s", i, req.Messages[0].Content)
		}
	}

	next := run([]provider.Response{{Text: "Done."}})
	if system := next[0].Messages[0].Content; !strings.Contains(system, "sum.go:Added:") {
		t.Errorf("the next goal did not refresh the symbols: %s", system)
	}
}
