package director

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestReplyIsMaskedWhileItIsWritten(t *testing.T) {
	t.Cleanup(mask.Forget)
	mask.Add("DELTA", "delta-value-zq71")
	var got []provider.Delta
	cfg := withMasks(Config{OnDelta: func(d provider.Delta) { got = append(got, d) }})
	for _, d := range []provider.Delta{
		{Text: "It is del"},
		{Text: "ta-val"},
		{Text: "ue-zq71."},
		{Reasoning: "delta-value-"},
		{Reasoning: "zq71 "},
		{Tool: "shell"},
		{Text: "delta-"},
		{Reset: true},
		{Text: "value-zq71"},
	} {
		cfg.OnDelta(d)
	}
	want := []provider.Delta{{Text: "It is "}, {Text: "[secret:DELTA]."}, {Reasoning: "[secret:DELTA] "}, {Tool: "shell"}, {Reset: true}, {Text: "value-zq71"}}
	if len(got) != len(want) {
		t.Fatalf("%d pieces, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("piece %d is not as expected", i)
		}
	}
}

func TestRequestsAreMasked(t *testing.T) {
	t.Cleanup(mask.Forget)
	const value = "request-value-zq72"
	mask.Add("REQUEST", value)
	replay := json.RawMessage(`{"signed":"nothing of it"}`)
	before := provider.Request{
		Messages: []provider.Message{
			{Role: "user", Content: "use " + value, Images: []provider.Image{{Name: value + ".png"}}},
			{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "1", Name: "shell", Arguments: json.RawMessage(`{"argv":["` + value + `"]}`)}}, Replay: json.RawMessage(`{"signed":"` + value + `"}`)},
			{Role: "assistant", Content: "hello", Replay: replay},
		},
		Tools: []provider.ToolDef{{Name: "shell", Description: "about " + value}},
	}
	after := maskRequest(before)
	raw, err := json.Marshal([]any{after.Messages, after.Tools})
	if err != nil || strings.Contains(string(raw), value) || strings.Count(string(raw), mask.Label("REQUEST")) != 4 {
		t.Errorf("the request is not masked everywhere: %v", err)
	}
	if after.Messages[1].Replay != nil || string(after.Messages[2].Replay) != string(replay) {
		t.Error("a signed reply with a value was sent, or one without it was dropped")
	}
	if !strings.Contains(before.Messages[0].Content, value) || !strings.Contains(string(before.Messages[1].ToolCalls[0].Arguments), value) {
		t.Error("masking changed the history, which the tools of the goal use")
	}
}

func TestEventsAndErrorsAreMasked(t *testing.T) {
	t.Cleanup(mask.Forget)
	const value = "event-value-zq73"
	mask.Add("EVENT", value)
	plain := observability.Event{Type: "zorp", Reason: "nothing of it"}
	var got []observability.Event
	var asked tools.CommandRequest
	cfg := withMasks(Config{
		OnEvent: func(ev observability.Event) { got = append(got, ev) },
		AskCommand: func(_ context.Context, req tools.CommandRequest) (tools.Answer, error) {
			asked = req
			return tools.Answer{}, nil
		},
	})
	cfg.OnEvent(plain)
	cfg.OnEvent(observability.Event{Type: "zorp", Reason: "it is " + value})
	if len(got) != 2 || got[0].Reason != plain.Reason || got[1].Type != "zorp" || got[1].Reason != "it is [secret:EVENT]" {
		t.Error("the events are not as expected")
	}
	if _, err := cfg.AskCommand(t.Context(), tools.CommandRequest{Argv: []string{"zorp", value}}); err != nil || asked.Argv[1] != "[secret:EVENT]" {
		t.Errorf("the question about a command is not masked: %v", err)
	}
	base := errors.New("server said " + value)
	if err := (maskedError{base}); err.Error() != "server said [secret:EVENT]" || !errors.Is(err, base) {
		t.Error("the error is not masked, or hides what it is")
	}
}
