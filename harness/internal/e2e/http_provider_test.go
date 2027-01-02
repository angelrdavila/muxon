package e2e

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestRunWithHTTPProvider(t *testing.T) {
	script := scripted.FixtureFix()
	var served atomic.Int32
	model := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		i := int(served.Add(1)) - 1
		if i >= len(script) {
			http.Error(w, "no more replies", http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatReply(script[i]))
	}))
	defer model.Close()

	home := t.TempDir()
	catalog := `{"providers":{"local":{"api":"openai_chat","base_url":"` + model.URL + `/v1","api_key_env":"E2E_KEY"}},
"models":[{"id":"e2e","provider":"local","model":"e2e","capabilities":{"context_window":131072,"tool_protocol":"native","edit_format":"search_replace"}}]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	dir := testutil.CopyFixture(t, "go-failing-test")
	cmd := exec.Command(buildMuxon(t), "run", "--model", "e2e", "-p", "fix the failing test", "--trust", "--directory", dir)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), "MUXON_HOME="+home, "E2E_KEY=test")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("run failed after %d requests: %v\n%s", served.Load(), err, out)
	}
	tracePath, err := latestTrace(dir)
	if err != nil {
		t.Fatal(err)
	}
	trace, err := os.ReadFile(tracePath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(trace), `"outcome":"done"`) || strings.Contains(string(trace), `"cell_id"`) {
		t.Fatalf("want a finished session without an eval cell, got trace: %s", trace)
	}
}

func chatReply(r provider.Response) map[string]any {
	msg := map[string]any{"role": "assistant", "content": r.Text}
	finish := "stop"
	if len(r.ToolCalls) > 0 {
		finish = "tool_calls"
		var calls []map[string]any
		for _, c := range r.ToolCalls {
			calls = append(calls, map[string]any{
				"id": c.ID, "type": "function",
				"function": map[string]string{"name": c.Name, "arguments": string(c.Arguments)},
			})
		}
		msg["tool_calls"] = calls
	}
	return map[string]any{
		"id":      "reply",
		"choices": []any{map[string]any{"message": msg, "finish_reason": finish}},
		"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 1},
	}
}
