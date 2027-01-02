package app

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func contextCall(input, output int) observability.Event {
	return observability.Event{
		Type: "model.call", Outcome: string(provider.CallOutcomeSuccess), ModelID: "zorp", InputTokens: input, OutputTokens: output,
		ContextWindow: 1000, ContextParts: observability.ContextParts{Rules: 10, Tools: 20, Conversation: 30, ToolUse: 33},
	}
}

func TestContextParts(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name                string
		input, output, want int
	}{
		{"reported", 401, 7, 408},
		{"fewer than estimated", 5, 1, 6},
		{"not reported", 0, 0, 93},
		{"only the reply reported", 0, 7, 100},
	} {
		var usage Usage
		usage.Add(contextCall(tt.input, tt.output))
		sum := 0
		for _, part := range usage.ContextParts() {
			if part.Tokens < 0 {
				t.Errorf("%s: %+v is negative", tt.name, part)
			}
			sum += part.Tokens
		}
		if usage.ContextTokens != tt.want || sum != tt.want {
			t.Errorf("%s: %d tokens, and the parts have %d, want %d", tt.name, usage.ContextTokens, sum, tt.want)
		}
	}
}

func TestContextSummary(t *testing.T) {
	t.Parallel()
	var usage Usage
	if got := usage.ContextSummary(); got != ContextUnknown {
		t.Errorf("before the first call: %q", got)
	}
	usage.Add(contextCall(240, 10))
	if got := usage.ContextSummary(); got != "250 of 1.0k tokens (25%)" {
		t.Errorf("after a call: %q", got)
	}
	failed := contextCall(0, 0)
	failed.Outcome = string(provider.CallOutcomeFailure)
	usage.Add(failed)
	if usage.ContextTokens != 250 {
		t.Errorf("a failed call changed the context to %d", usage.ContextTokens)
	}
	usage.Add(contextCall(1200, 0))
	if got := usage.ContextShare(); got != 1 {
		t.Errorf("a context over the window is %v full", got)
	}
	usage.ForgetContext()
	if got := usage.ContextSummary(); got != ContextUnknown {
		t.Errorf("after the conversation started over: %q", got)
	}
}
