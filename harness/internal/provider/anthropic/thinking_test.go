package anthropic

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func streamed(events ...string) string {
	var b strings.Builder
	for _, event := range events {
		b.WriteString("event: x\ndata: " + event + "\n\n")
	}
	return b.String()
}

func thinkingReply(signature, call string) string {
	return streamed(
		`{"type":"message_start","message":{"id":"msg_1","content":[],"usage":{"input_tokens":10,"cache_read_input_tokens":4,"output_tokens":1}}}`,
		`{"type":"content_block_start","index":0,"content_block":{"type":"thinking","thinking":"","signature":""}}`,
		`{"type":"ping"}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"Look "}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"thinking_delta","thinking":"first."}}`,
		`{"type":"content_block_delta","index":0,"delta":{"type":"signature_delta","signature":"`+signature+`"}}`,
		`{"type":"content_block_stop","index":0}`,
		`{"type":"content_block_start","index":1,"content_block":{"type":"text","text":""}}`,
		`{"type":"content_block_delta","index":1,"delta":{"type":"text_delta","text":"Reading."}}`,
		`{"type":"content_block_start","index":2,"content_block":{"type":"tool_use","id":"`+call+`","name":"read","input":{}}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"{\"path\":"}}`,
		`{"type":"content_block_delta","index":2,"delta":{"type":"input_json_delta","partial_json":"\"a.go\"}"}}`,
		`{"type":"message_delta","delta":{"stop_reason":"tool_use"},"usage":{"output_tokens":42}}`,
		`{"type":"message_stop"}`,
	)
}

func TestCompleteReadsStream(t *testing.T) {
	client, _ := newTestClient(t, reply{200, thinkingReply("sig_1", "toolu_1")})
	var seen provider.Delta
	out, err := client.Complete(t.Context(), provider.Request{
		ModelID: "zorp", Messages: []provider.Message{{Role: "user", Content: "hi"}},
		OnDelta: func(d provider.Delta) {
			seen.Text, seen.Reasoning, seen.Tool = seen.Text+d.Text, seen.Reasoning+d.Reasoning, seen.Tool+d.Tool
		},
	})
	if err != nil {
		t.Fatal(err)
	}
	if seen != (provider.Delta{Text: "Reading.", Reasoning: "Look first.", Tool: "read"}) {
		t.Errorf("shown while it came: %+v", seen)
	}
	if out.Text != "Reading." || out.Reasoning != "Look first." || len(out.ToolCalls) != 1 || string(out.ToolCalls[0].Arguments) != `{"path":"a.go"}` {
		t.Errorf("Complete() = %+v", out)
	}
	if out.Usage.InputTokens != 14 || out.Usage.OutputTokens != 42 || out.FinishReason != "tool_calls" {
		t.Errorf("usage = %+v, finish reason %q", out.Usage, out.FinishReason)
	}
}

func TestStreamFailures(t *testing.T) {
	half := streamed(`{"type":"message_start","message":{"id":"m","usage":{"input_tokens":1}}}`, `{"type":"content_block_start","index":0,"content_block":{"type":"text","text":"half"}}`)
	for _, tt := range []struct {
		name    string
		replies []reply
		asked   int
		wantErr string
	}{
		{name: "cut off", replies: []reply{{200, half}, {200, okBody}}, asked: 2},
		{name: "overloaded", replies: []reply{{200, half + streamed(`{"type":"error","error":{"type":"overloaded_error","message":"busy"}}`)}, {200, okBody}}, asked: 2},
		{name: "refused", replies: []reply{{200, half + streamed(`{"type":"error","error":{"type":"invalid_request_error","message":"no"}}`)}}, asked: 1, wantErr: "no"},
		{name: "no streams", replies: []reply{{400, `{"error":{"type":"invalid_request_error","message":"streaming is off"}}`}, {200, okBody}}, asked: 2},
	} {
		t.Run(tt.name, func(t *testing.T) {
			client, api := newTestClient(t, tt.replies...)
			shown := ""
			out, err := client.Complete(t.Context(), provider.Request{
				ModelID: "zorp", Messages: []provider.Message{{Role: "user", Content: "hi"}},
				OnDelta: func(d provider.Delta) {
					if shown += d.Text; d.Reset {
						shown = ""
					}
				},
			})
			if len(api.bodies) != tt.asked {
				t.Errorf("asked %d times, want %d", len(api.bodies), tt.asked)
			}
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) || shown != "" {
					t.Errorf("Complete() = %v with %q shown, want an error with %q", err, shown, tt.wantErr)
				}
				return
			}
			if err != nil || out.Text != "hi" {
				t.Errorf("Complete() = %q, %v", out.Text, err)
			}
		})
	}
}

func blockKinds(t *testing.T, body []byte) string {
	t.Helper()
	var sent struct {
		Messages []struct {
			Role    string
			Content []struct{ Type, Text, Signature string }
		}
	}
	if err := json.Unmarshal(body, &sent); err != nil {
		t.Fatal(err)
	}
	var kinds []string
	for _, m := range sent.Messages {
		for _, b := range m.Content {
			kinds = append(kinds, strings.TrimSpace(b.Type+" "+b.Text+b.Signature))
		}
	}
	return strings.Join(kinds, ", ")
}

func TestThinkingGoesBackBehindTheSamePrompt(t *testing.T) {
	tools := []provider.ToolDef{{Name: "read"}}
	note := func(text string) provider.Message { return provider.Message{Role: "user", Content: text} }
	history := []provider.Message{{Role: "system", Content: "rules"}, {Role: "user", Content: "fix it"}}
	ask := func(client *Client, model string, last string) provider.Response {
		t.Helper()
		out, err := client.Complete(context.Background(), provider.Request{ModelID: model, Tools: tools, Messages: append(slices.Clone(history), note(last))})
		if err != nil {
			t.Fatal(err)
		}
		return out
	}
	answer := func(out provider.Response) {
		call := out.ToolCalls[0]
		history = append(history,
			provider.Message{Role: "assistant", Content: out.Text, ToolCalls: out.ToolCalls, Replay: out.Replay},
			provider.Message{Role: "tool", ToolCallID: call.ID, Name: call.Name, Content: "package a"})
	}

	client, api := newTestClient(t, reply{200, thinkingReply("sig_1", "toolu_1")}, reply{200, thinkingReply("sig_2", "toolu_2")}, reply{200, okBody})
	answer(ask(client, "zorp", "round 1"))
	answer(ask(client, "zorp", "round 2"))
	ask(client, "zorp", "round 3")
	const both = "text fix it, text round 1, thinking sig_1, text Reading., tool_use, tool_result, text round 2, thinking sig_2, text Reading., tool_use, tool_result, text round 3"
	if got := blockKinds(t, api.bodies[2]); got != both {
		t.Errorf("third request:\n%s\nwant:\n%s", got, both)
	}

	ask(client, "other", "round 3")
	const without = "text fix it, text Reading., tool_use, tool_result, text Reading., tool_use, tool_result, text round 3"
	if got := blockKinds(t, api.bodies[3]); got != without {
		t.Errorf("request to another model:\n%s\nwant:\n%s", got, without)
	}

	history[3].Content = "shortened"
	ask(client, "zorp", "round 4")
	const shortened = "text fix it, text round 1, thinking sig_1, text Reading., tool_use, tool_result, text Reading., tool_use, tool_result, text round 4"
	if got := blockKinds(t, api.bodies[4]); got != shortened {
		t.Errorf("request with an earlier result changed:\n%s\nwant:\n%s", got, shortened)
	}
}

func TestThinkingThatTheServerRefuses(t *testing.T) {
	client, api := newTestClient(t,
		reply{200, thinkingReply("sig_1", "toolu_1")},
		reply{http.StatusBadRequest, `{"error":{"type":"invalid_request_error","message":"The block is bound to a different conversation"}}`},
		reply{200, okBody})
	req := provider.Request{ModelID: "zorp", Tools: []provider.ToolDef{{Name: "read"}}, Messages: []provider.Message{{Role: "user", Content: "fix it"}}}
	out, err := client.Complete(t.Context(), req)
	if err != nil {
		t.Fatal(err)
	}
	req.Messages = append(req.Messages, provider.Message{Role: "assistant", Content: out.Text, ToolCalls: out.ToolCalls, Replay: out.Replay},
		provider.Message{Role: "tool", ToolCallID: "toolu_1", Name: "read", Content: "package a"})
	for range 2 {
		if _, err := client.Complete(t.Context(), req); err != nil {
			t.Fatal(err)
		}
	}
	if len(api.bodies) != 4 {
		t.Fatalf("asked %d times, want 4: the refusal must be remembered", len(api.bodies))
	}
	for i, want := range []bool{1: true, 2: false, 3: false} {
		if i > 0 && strings.Contains(string(api.bodies[i]), "sig_1") != want {
			t.Errorf("request %d has the thinking: %v, want %v", i, !want, want)
		}
	}
}
