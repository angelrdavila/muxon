package toolcall

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestLiveReplySplitsThinkingWhereverThePiecesEnd(t *testing.T) {
	const reply = "Hi <b>.<think>a < b</think> Done<think>more</think>!"
	for size := 1; size <= len(reply); size++ {
		var text, reasoning strings.Builder
		live := liveReply{text: true, show: func(d provider.Delta) {
			text.WriteString(d.Text)
			reasoning.WriteString(d.Reasoning)
		}}
		for rest := reply; rest != ""; {
			n := min(size, len(rest))
			live.delta(provider.Delta{Text: rest[:n]})
			rest = rest[n:]
		}
		if text.String() != "Hi <b>. Done!" || reasoning.String() != "a < bmore" {
			t.Fatalf("pieces of %d: text %q, reasoning %q", size, text.String(), reasoning.String())
		}
	}
}

func TestLiveReplyStartsOver(t *testing.T) {
	var got []provider.Delta
	live := liveReply{text: true, tool: "zorp", show: func(d provider.Delta) { got = append(got, d) }}
	live.delta(provider.Delta{Text: "<think>half <"})
	live.delta(provider.Delta{Reset: true})
	live.delta(provider.Delta{Text: "whole"})
	want := []provider.Delta{{Reasoning: "half "}, {Reset: true}, {Tool: "zorp"}, {Text: "whole"}}
	if len(got) != len(want) {
		t.Fatalf("pieces = %+v", got)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("piece %d = %+v, want %+v", i, got[i], want[i])
		}
	}
}

func TestToolCallsWrittenAsTextShowProgress(t *testing.T) {
	specs := []tools.Spec{{Name: "read", Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}},"required":["path"]}`)}}
	for _, protocol := range []string{"two_step", "fenced"} {
		p := scripted.New([]provider.Response{{Text: `<think>which one</think>{"tool": "read"}`}, {Text: `{"path": "a.go"}`}})
		var pieces provider.Delta
		req := provider.Request{ModelID: "m", OnDelta: func(d provider.Delta) {
			pieces.Text += d.Text
			pieces.Reasoning += d.Reasoning
			pieces.Tool += d.Tool
		}}
		out, _, err := Next(t.Context(), p, req, DispatchInput{ToolProtocol: protocol, Phase: tools.PhasePlanning, Specs: specs})
		if err != nil || len(out.Calls) != 1 {
			t.Fatalf("%s: calls %+v, %v", protocol, out.Calls, err)
		}
		if pieces != (provider.Delta{Reasoning: "which one", Tool: "read"}) {
			t.Errorf("%s: pieces = %+v, want the reasoning and the tool, no JSON", protocol, pieces)
		}
	}
}
