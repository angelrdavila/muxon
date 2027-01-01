package ollama

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

type recorder struct{ records []provider.CallRecord }

func (r *recorder) RecordCall(record provider.CallRecord) error {
	r.records = append(r.records, record)
	return nil
}

func serve(t *testing.T, status int, reply string, got *map[string]any) *Client {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if got != nil {
			if err := json.NewDecoder(r.Body).Decode(got); err != nil {
				t.Error(err)
			}
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(reply))
	}))
	t.Cleanup(srv.Close)
	return NewClient(srv.URL+"/", 8192)
}

func TestCompleteSendsWindowAndReadsToolCall(t *testing.T) {
	var got map[string]any
	c := serve(t, http.StatusOK, `{"message":{"role":"assistant","content":"","thinking":"hm","tool_calls":[{"id":"call_1","function":{"name":"read","arguments":{"path":"a.go"}}}]},"done_reason":"stop","prompt_eval_count":143,"prompt_eval_cached_count":100,"eval_count":20}`, &got)
	rec := &recorder{}
	resp, err := c.Complete(context.Background(), provider.Request{
		ModelID: "qwen", MaxOutputTokens: 500, CallRecorder: rec, Call: provider.CallIdentity{RequestID: "r", Role: "worker", CallID: "c"},
		Messages: []provider.Message{
			{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "0", Name: "list", Arguments: json.RawMessage(`{"path": broken`)}}},
			{Role: "tool", Name: "list", ToolCallID: "0", Content: "a.go"},
		},
		ResponseFormat: provider.ResponseFormat{Kind: provider.FormatJSONSchema, Schema: map[string]any{"type": "object"}},
	})
	if err != nil {
		t.Fatal(err)
	}
	options := got["options"].(map[string]any)
	if options["num_ctx"] != 8192.0 || options["num_predict"] != 500.0 || got["truncate"] != false || got["stream"] != false {
		t.Errorf("request = %v", got)
	}
	if format, ok := got["format"].(map[string]any); !ok || format["type"] != "object" {
		t.Errorf("format = %v", got["format"])
	}
	checkReply(t, resp)
	if len(rec.records) != 1 || rec.records[0].Outcome != provider.CallOutcomeSuccess {
		t.Errorf("records = %+v", rec.records)
	}
}

func checkReply(t *testing.T, resp provider.Response) {
	t.Helper()
	if len(resp.ToolCalls) != 1 || string(resp.ToolCalls[0].Arguments) != `{"path":"a.go"}` || resp.Reasoning != "hm" || resp.FinishReason != "tool_calls" {
		t.Errorf("response = %+v", resp)
	}
	if !resp.Usage.Complete || resp.Usage.InputTokens != 143 || resp.Usage.OutputTokens != 20 || resp.Usage.CachedTokens != 100 {
		t.Errorf("usage = %+v", resp.Usage)
	}
}

func TestPromptOverTheWindowIsAnError(t *testing.T) {
	c := serve(t, http.StatusBadRequest, `{"error":"request (5030 tokens) exceeds the available context size (2048 tokens), try increasing it"}`, nil)
	_, err := c.Complete(context.Background(), provider.Request{ModelID: "qwen"})
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != provider.APIErrorContextLength {
		t.Fatalf("err = %v", err)
	}
}

func TestListModelsSkipsEmbeddings(t *testing.T) {
	c := serve(t, http.StatusOK, `{"models":[{"name":"qwen2.5:7b","details":{"context_length":32768},"capabilities":["completion","tools"]},{"name":"nomic-embed-text","capabilities":["embedding"]},{"name":"old:latest"}]}`, nil)
	models, err := c.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0] != (Model{Name: "qwen2.5:7b", ContextWindow: 32768, Tools: true}) || models[1].Tools {
		t.Fatalf("models = %+v", models)
	}
}
