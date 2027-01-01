package toolcall

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func calls(n int) provider.Response {
	out := provider.Response{FinishReason: "tool_calls"}
	for i := 0; i < n; i++ {
		out.ToolCalls = append(out.ToolCalls, provider.ToolCall{ID: string(rune('a' + i)), Name: "read"})
	}
	return out
}

func TestParseNativeBatch(t *testing.T) {
	got, err := ParseNative(calls(MaxBatchCalls + 1))
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Calls) != MaxBatchCalls+1 {
		t.Fatalf("calls = %d, want %d", len(got.Calls), MaxBatchCalls+1)
	}
}
