package toolcall

import (
	"context"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// DispatchInput selects the tool-calling protocol.
type DispatchInput struct {
	ToolProtocol     string
	Phase            string
	Specs            []tools.Spec
	StructuredOutput string
	DisableSalvage   bool
}

// Outcome is a parsed tool call from a model response.
type Outcome struct {
	Calls    []provider.ToolCall
	Text     string
	Salvaged bool
}

// Next completes one tool-calling turn for the model protocol. Only a native call keeps its
// Replay, because muxon writes the calls of the other protocols itself.
func Next(ctx context.Context, p provider.Provider, req provider.Request, in DispatchInput) (Outcome, provider.Response, error) {
	switch in.ToolProtocol {
	case "two_step":
		o, r, err := NextTwoStep(ctx, p, req, TwoStepInput{
			Protocol: in.ToolProtocol, Phase: in.Phase, Specs: in.Specs,
			StructuredOutput: in.StructuredOutput, DisableSalvage: in.DisableSalvage,
		})
		r.Replay = nil
		return Outcome{Calls: o.Calls, Text: o.Text, Salvaged: o.Salvaged}, r, err
	case "fenced":
		o, r, err := NextFenced(ctx, p, req, TwoStepInput{
			Protocol: in.ToolProtocol, Phase: in.Phase, Specs: in.Specs,
			StructuredOutput: in.StructuredOutput, DisableSalvage: in.DisableSalvage,
		})
		r.Replay = nil
		return Outcome{Calls: o.Calls, Text: o.Text, Salvaged: o.Salvaged}, r, err
	default:
		return nextNative(ctx, p, req)
	}
}

func nextNative(ctx context.Context, p provider.Provider, req provider.Request) (Outcome, provider.Response, error) {
	req = withProtocolCall(req, "native", "native")
	if show := req.OnDelta; show != nil {
		req.OnDelta = (&liveReply{show: show, text: true}).delta
	}
	resp, err := p.Complete(ctx, req)
	if err != nil {
		return Outcome{}, resp, err
	}
	text := StripReasoning(resp.Text)
	resp.Text = text
	out, err := ParseNative(resp)
	if err != nil && text != "" {
		return Outcome{Text: text}, resp, err
	}
	return Outcome{Calls: out.Calls, Text: out.Text}, resp, err
}
