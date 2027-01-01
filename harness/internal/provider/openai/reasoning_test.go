package openai

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// reasoningServer answers with reply, unless refuse returns why it does not take a request.
func reasoningServer(t *testing.T, reply string, refuse func(body string) string) (*Client, *[]string) {
	t.Helper()
	var bodies []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		if why := refuse(string(body)); why != "" {
			http.Error(w, why, http.StatusBadRequest)
			return
		}
		fmt.Fprint(w, reply)
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, "")
	c.retryBackoff = time.Millisecond
	return c, &bodies
}

func takesAll(string) string { return "" }

func toolTurn(replay json.RawMessage) []provider.Message {
	return append(hello(),
		provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c0", Name: "ls", Arguments: json.RawMessage(`{}`)}}},
		provider.Message{Role: "tool", ToolCallID: "c0", Content: "a.go"},
		provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "c1", Name: "ls", Arguments: json.RawMessage(`{}`)}}, Replay: replay},
		provider.Message{Role: "tool", ToolCallID: "c1", Content: "b.go"})
}

func TestReasoningGoesBackInItsField(t *testing.T) {
	chunk := func(delta string) string { return `data: {"choices":[{"delta":` + delta + `}]}` + "\n\n" }
	const end = `data: {"choices":[],"usage":{"prompt_tokens":1,"completion_tokens":1}}` + "\n\ndata: [DONE]\n\n"
	const call = `"tool_calls":[{"index":0,"id":"c1","type":"function","function":{"name":"ls","arguments":"{}"}}]`
	for _, tt := range []struct{ name, reply, want string }{
		{"whole", `{"choices":[{"message":{"reasoning_content":"Hm, yes",` + call + `}}]}`, `"reasoning_content":"Hm, yes"`},
		{"streamed", chunk(`{"reasoning_content":"Hm, "}`) + chunk(`{"reasoning_content":"yes",`+call+`}`) + end, `"reasoning_content":"Hm, yes"`},
		{"other name", chunk(`{"reasoning":"Hm, "}`) + chunk(`{"reasoning":"yes",`+call+`}`) + end, `"reasoning":"Hm, yes"`},
		{
			"details",
			chunk(`{"reasoning_details":[{"type":"reasoning.text","index":0,"text":"Hm, ","signature":null}]}`) +
				chunk(`{"reasoning_details":[{"type":"reasoning.text","index":0,"text":"yes"}]}`) +
				chunk(`{"reasoning_details":[{"type":"reasoning.text","index":0,"signature":"s"}]}`) +
				chunk(`{"reasoning_details":[{"type":"reasoning.encrypted","index":1,"data":"x"}],`+call+`}`) + end,
			`"reasoning_details":[{"index":0,"signature":"s","text":"Hm, yes","type":"reasoning.text"},{"type":"reasoning.encrypted","index":1,"data":"x"}]`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, bodies := reasoningServer(t, tt.reply, takesAll)
			out, err := c.Complete(t.Context(), provider.Request{ModelID: "zorp", Messages: hello(), OnDelta: func(provider.Delta) {}})
			if err != nil {
				t.Fatal(err)
			}
			for model, want := range map[string]bool{"zorp": true, "other": false} {
				if _, err := c.Complete(t.Context(), provider.Request{ModelID: model, Messages: toolTurn(out.Replay), OnDelta: func(provider.Delta) {}}); err != nil {
					t.Fatal(err)
				}
				if got := (*bodies)[len(*bodies)-1]; strings.Contains(got, tt.want) != want {
					t.Errorf("request to %s has %s: %v, want %v\n%s", model, tt.want, !want, want, got)
				}
			}
		})
	}
}

func TestReasoningThatTheServerWantsOrRefuses(t *testing.T) {
	const reply = `{"choices":[{"message":{"content":"ok"}}]}`
	for _, tt := range []struct {
		name   string
		refuse func(string) string
		// first and then are how many requests two calls take.
		first, then int
		want, never string
	}{
		{
			name: "wants it in every reply",
			refuse: func(body string) string {
				if strings.Count(body, `"reasoning_content"`) < 2 {
					return "The reasoning_content in the thinking mode must be passed back to the API."
				}
				return ""
			},
			first: 2, then: 1, want: `"reasoning_content":""`,
		},
		{
			name: "refuses it",
			refuse: func(body string) string {
				if strings.Contains(body, `"reasoning_content"`) {
					return "unknown field"
				}
				return ""
			},
			first: 2, then: 1, never: `"reasoning_content"`,
		},
	} {
		t.Run(tt.name, func(t *testing.T) {
			c, bodies := reasoningServer(t, reply, tt.refuse)
			replay := provider.SealReplay(c.chatOrigin("zorp"), json.RawMessage(`{"reasoning_content":"Hm"}`))
			for i, want := range []int{tt.first, tt.then} {
				*bodies = nil
				if _, err := c.Complete(t.Context(), provider.Request{ModelID: "zorp", Messages: toolTurn(replay)}); err != nil {
					t.Fatal(err)
				}
				last := (*bodies)[len(*bodies)-1]
				if len(*bodies) != want || !strings.Contains(last, tt.want) || tt.never != "" && strings.Contains(last, tt.never) {
					t.Errorf("call %d took %d requests, want %d; the last one is %s", i+1, len(*bodies), want, last)
				}
			}
		})
	}
}

func TestResponsesStreamsLongReplies(t *testing.T) {
	asked := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked++
		for range 6 {
			fmt.Fprint(w, events(`{"type":"response.in_progress"}`))
			w.(http.Flusher).Flush()
			time.Sleep(60 * time.Millisecond)
		}
		fmt.Fprint(w, events(`{"type":"response.completed","response":{"output":[`+streamedText+`]}}`))
	}))
	t.Cleanup(srv.Close)
	c := NewClient(srv.URL, "")
	c.ResponsesModels = []string{AllModels}
	c.HTTPClient.Timeout = 200 * time.Millisecond
	out, err := c.Complete(t.Context(), provider.Request{ModelID: "zorp", Messages: hello()})
	if err != nil || out.Text != "Hello" || asked != 1 {
		t.Errorf("Complete() = %q, %v after %d requests, want one", out.Text, err, asked)
	}
}

func TestResponsesWithoutStreams(t *testing.T) {
	c, bodies := reasoningServer(t, `{"output":[`+streamedText+`]}`, func(body string) string {
		if strings.Contains(body, `"stream":true`) {
			return "no streams here"
		}
		return ""
	})
	c.ResponsesModels = []string{AllModels}
	for _, want := range []int{2, 1} {
		*bodies = nil
		out, err := c.Complete(t.Context(), provider.Request{ModelID: "zorp", Messages: hello()})
		if err != nil || out.Text != "Hello" || len(*bodies) != want {
			t.Errorf("Complete() = %q, %v after %d requests, want %d", out.Text, err, len(*bodies), want)
		}
	}
}

func TestResponsesDropsReasoningThatTheServerCannotRead(t *testing.T) {
	c, bodies := reasoningServer(t, `{"output":[`+streamedText+`]}`, func(body string) string {
		if strings.Contains(body, `"encrypted_content":"old"`) {
			return "The encrypted content could not be verified."
		}
		return ""
	})
	c.ResponsesModels = []string{AllModels}
	replay := provider.SealReplay(c.responsesOrigin("zorp"), json.RawMessage(`[{"type":"reasoning","encrypted_content":"old"},`+streamedToolCall+`]`))
	out, err := c.Complete(t.Context(), provider.Request{ModelID: "zorp", Messages: toolTurn(replay)})
	if err != nil || out.Text != "Hello" || len(*bodies) != 2 {
		t.Errorf("Complete() = %q, %v after %d requests, want 2", out.Text, err, len(*bodies))
	}
}

func TestResponsesRemembersThatReasoningIsRefused(t *testing.T) {
	c, bodies := reasoningServer(t, `{"output":[`+streamedText+`]}`, func(body string) string {
		if strings.Contains(body, "reasoning.encrypted_content") {
			return "reasoning.encrypted_content is not supported"
		}
		return ""
	})
	c.ResponsesModels = []string{AllModels}
	for _, want := range []int{2, 1, 1} {
		*bodies = nil
		out, err := c.Complete(t.Context(), provider.Request{ModelID: "zorp", Messages: hello()})
		if err != nil || out.Text != "Hello" || len(*bodies) != want {
			t.Errorf("Complete() = %q, %v after %d requests, want %d", out.Text, err, len(*bodies), want)
		}
	}
}
