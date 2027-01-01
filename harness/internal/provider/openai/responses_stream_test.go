package openai

import (
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	streamedReasoning = `{"type":"reasoning","id":"rs_1","summary":[],"encrypted_content":"secret"}`
	streamedToolCall  = `{"type":"function_call","call_id":"c1","name":"bash","arguments":"{\"command\":\"ls\"}"}`
	streamedText      = `{"type":"message","role":"assistant","content":[{"type":"output_text","text":"Hello"}]}`
	streamedUsage     = `"usage":{"input_tokens":10,"output_tokens":5}`
)

func events(all ...string) string {
	var b strings.Builder
	for _, event := range all {
		b.WriteString("event: something\ndata: " + event + "\n\n")
	}
	return b.String()
}

// planServer answers each request with the next of replies, and keeps the bodies.
func planServer(t *testing.T, status int, replies ...string) (*Client, *[]map[string]any) {
	t.Helper()
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("read the request: %v", err)
		}
		bodies = append(bodies, body)
		w.WriteHeader(status)
		_, _ = io.WriteString(w, replies[min(len(bodies), len(replies))-1])
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, "")
	c.ResponsesModels, c.StreamOnly, c.NoOutputLimit, c.retryBackoff = []string{AllModels}, true, true, 1
	return c, &bodies
}

func hello() []provider.Message {
	return []provider.Message{{Role: "system", Content: "Be kind."}, {Role: "user", Content: "Hi"}}
}

func TestStreamOnlyResponses(t *testing.T) {
	for name, last := range map[string]string{
		"reply in the last event": `{"type":"response.completed","response":{"id":"r1","status":"completed","output":[` + streamedReasoning + `,` + streamedText + `,` + streamedToolCall + `],` + streamedUsage + `}}`,
		"reply only in the items": `{"type":"response.completed","response":{"id":"r1","status":"completed","output":[],` + streamedUsage + `}}`,
	} {
		t.Run(name, func(t *testing.T) {
			c, bodies := planServer(t, http.StatusOK, events(
				`{"type":"response.created","response":{"id":"r1"}}`,
				`{"type":"response.reasoning_summary_text.delta","delta":"Hm"}`,
				`{"type":"response.output_item.done","item":`+streamedReasoning+`}`,
				`{"type":"response.output_text.delta","delta":"Hel"}`,
				`{"type":"response.output_text.delta","delta":"lo"}`,
				`{"type":"response.output_item.done","item":`+streamedText+`}`,
				`{"type":"response.output_item.added","item":{"type":"function_call","name":"bash"}}`,
				`{"type":"response.function_call_arguments.delta","delta":{"new":"form"}}`,
				`{"type":"response.output_item.done","item":`+streamedToolCall+`}`,
				`{"type":"response.something_new","delta":7}`,
				last,
			)+"data: [DONE]\n\n")
			var seen provider.Delta
			out, err := c.Complete(t.Context(), provider.Request{ModelID: "m", Messages: hello(), MaxOutputTokens: 100, OnDelta: func(d provider.Delta) {
				seen.Text += d.Text
				seen.Reasoning += d.Reasoning
				seen.Tool += d.Tool
			}})
			if err != nil {
				t.Fatal(err)
			}
			if out.Text != "Hello" || len(out.ToolCalls) != 1 || out.ToolCalls[0].Name != "bash" || !out.Usage.Present {
				t.Errorf("Complete() = %+v", out)
			}
			if seen != (provider.Delta{Text: "Hello", Reasoning: "Hm", Tool: "bash"}) {
				t.Errorf("shown while it came: %+v", seen)
			}
			body := (*bodies)[0]
			if body["stream"] != true || body["store"] != false || body["instructions"] != "Be kind." {
				t.Errorf("the request has stream %v, store %v, instructions %v", body["stream"], body["store"], body["instructions"])
			}
			if _, ok := body["max_output_tokens"]; ok {
				t.Error("the request has a limit for the output")
			}

			replay := append(hello(), provider.Message{Role: "assistant", Replay: out.Replay}, provider.Message{Role: "tool", ToolCallID: "c1", Content: "a.go"})
			if _, err := c.Complete(t.Context(), provider.Request{ModelID: "m", Messages: replay}); err != nil {
				t.Fatal(err)
			}
			if input, _ := json.Marshal((*bodies)[1]["input"]); !strings.Contains(string(input), `"encrypted_content":"secret"`) {
				t.Errorf("the next request lost the reasoning: %s", input)
			}
		})
	}
}

func TestStreamOnlyDropsReasoningThatIsStoredElsewhere(t *testing.T) {
	c, bodies := planServer(t, http.StatusOK, events(`{"type":"response.completed","response":{"output":[`+streamedText+`]}}`))
	old := json.RawMessage(`[{"type":"reasoning","id":"rs_0","summary":[]},` + streamedToolCall + `]`)
	messages := append(hello(), provider.Message{Role: "assistant", Replay: provider.SealReplay(c.responsesOrigin("m"), old)}, provider.Message{Role: "tool", ToolCallID: "c1", Content: "a.go"})
	if _, err := c.Complete(t.Context(), provider.Request{ModelID: "m", Messages: messages}); err != nil {
		t.Fatal(err)
	}
	input, _ := json.Marshal((*bodies)[0]["input"])
	if strings.Contains(string(input), "rs_0") || !strings.Contains(string(input), `"call_id":"c1"`) {
		t.Errorf("the request has %s", input)
	}
}

func TestStreamOnlyFailures(t *testing.T) {
	for _, tt := range []struct {
		name, body, want string
		status, asked    int
		kind             provider.APIErrorKind
	}{
		{name: "failed", status: 200, asked: maxAttempts, want: "the model broke", body: events(`{"type":"response.failed","response":{"error":{"code":"server_error","message":"the model broke"}}}`)},
		{name: "failed without a reason", status: 200, asked: maxAttempts, want: "no reason", body: events(`{"type":"response.failed","response":{}}`)},
		{name: "error event", status: 200, asked: maxAttempts, want: "bad thing", body: events(`{"type":"error","code":"zorp","message":"bad thing"}`)},
		{name: "error object in the event", status: 200, asked: maxAttempts, want: "bad thing", body: events(`{"type":"error","error":{"code":500,"message":"bad thing"}}`)},
		{name: "used up during the stream", status: 200, asked: 1, want: "chatgpt.com/settings/usage", kind: provider.APIErrorRefused, body: events(`{"type":"error","code":"subscription_sharing_usage_limit_exceeded","message":"x"}`)},
		{name: "used up", status: 429, asked: 1, want: "chatgpt.com/settings/usage", kind: provider.APIErrorRefused, body: `{"error":{"code":"subscription_sharing_usage_limit_exceeded","message":"x"}}`},
		{name: "not eligible", status: 403, asked: 1, want: "can't use its plan", kind: provider.APIErrorRefused, body: `{"error":{"code":"subscription_sharing_user_not_eligible","message":"x"}}`},
		{name: "too long", status: 200, asked: 1, want: "context", kind: provider.APIErrorContextLength, body: events(`{"type":"response.failed","response":{"error":{"code":"context_length_exceeded","message":"Your input exceeds the context window of this model."}}}`)},
		{name: "unknown refusal", status: 400, asked: 1, want: "Unsupported parameter", body: `{"detail":"Unsupported parameter: zorp"}`},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, bodies := planServer(t, tt.status, tt.body)
			_, err := c.Complete(t.Context(), provider.Request{ModelID: "m", Messages: hello()})
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Fatalf("Complete() = %v, want %q", err, tt.want)
			}
			var apiErr *provider.APIError
			if tt.kind != "" && (!errors.As(err, &apiErr) || apiErr.Kind != tt.kind) {
				t.Errorf("Complete() = %#v, want the kind %q", err, tt.kind)
			}
			if len(*bodies) != tt.asked {
				t.Errorf("asked %d times, want %d", len(*bodies), tt.asked)
			}
		})
	}
}

func TestStreamOnlyRetriesAReplyThatIsCut(t *testing.T) {
	c, bodies := planServer(t, http.StatusOK,
		events(`{"type":"response.output_text.delta","delta":"Hel"}`),
		events(`{"type":"response.completed","response":{"output":[`+streamedText+`]}}`))
	var deltas []provider.Delta
	out, err := c.Complete(t.Context(), provider.Request{ModelID: "m", Messages: hello(), OnDelta: func(d provider.Delta) { deltas = append(deltas, d) }})
	if err != nil || out.Text != "Hello" || len(*bodies) != 2 {
		t.Fatalf("Complete() = %q, %v after %d requests", out.Text, err, len(*bodies))
	}
	if !slices.Contains(deltas, provider.Delta{Reset: true}) {
		t.Errorf("the half reply was not taken back: %+v", deltas)
	}
}

func TestStreamOnlyTakesACompleteReply(t *testing.T) {
	c, _ := planServer(t, http.StatusOK, "{\n\"output\":["+streamedText+"]}")
	if out, err := c.Complete(t.Context(), provider.Request{ModelID: "m", Messages: hello()}); err != nil || out.Text != "Hello" {
		t.Errorf("Complete() = %q, %v", out.Text, err)
	}
}

func TestListModelsOfAPlan(t *testing.T) {
	c, _ := planServer(t, http.StatusOK, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, `{"models":[{"slug":"z","visibility":"list"},{"slug":"hidden","visibility":"hide"},{"slug":"a","display_name":"A","visibility":"list"},{"slug":"b"}]}`)
	}))
	t.Cleanup(srv.Close)
	c.BaseURL = srv.URL
	models, err := c.ListModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	got := map[string]int{}
	for _, m := range models {
		got[m.ID] = m.Position
	}
	if len(got) != 3 || got["z"] > got["a"] || got["a"] > got["b"] {
		t.Errorf("ListModels() gives the positions %v", got)
	}
}
