package toolcall

import (
	"context"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// TwoStepInput drives a name-then-args tool turn.
type TwoStepInput struct {
	Protocol         string
	Phase            string
	Specs            []tools.Spec
	StructuredOutput string
	DisableSalvage   bool
}

// NextTwoStep runs two-step tool calling.
func NextTwoStep(ctx context.Context, p provider.Provider, req provider.Request, in TwoStepInput) (Outcome, provider.Response, error) {
	allowed := activeSpecs(in.Phase, in.Specs)
	names := make([]string, 0, len(allowed))
	nameToSpec := make(map[string]tools.Spec)
	for _, s := range allowed {
		names = append(names, s.Name)
		nameToSpec[s.Name] = s
	}
	protocol := in.Protocol
	if protocol == "" {
		protocol = "two_step"
	}
	req1 := withProtocolCall(req, protocol+"_step_1", "step-1")
	req1.Tools = nil
	if show := req.OnDelta; show != nil {
		req1.OnDelta = (&liveReply{show: show}).delta
	}
	format, err := structuredFormat(Step1Schema(names), in.StructuredOutput)
	if err != nil {
		return Outcome{}, provider.Response{}, err
	}
	req1.ResponseFormat = format
	resp1, err := completeWithConstraintRetry(ctx, p, req1)
	if err != nil {
		return Outcome{}, resp1, err
	}
	toolName, err := pickToolName(resp1, nameToSpec)
	if err != nil {
		return Outcome{}, resp1, fmt.Errorf("%w: two_step step1: %w", ErrMalformed, err)
	}
	spec := nameToSpec[toolName]
	req2 := withProtocolCall(req, protocol+"_step_2", "step-2")
	if show := req.OnDelta; show != nil {
		show(provider.Delta{Tool: toolName})
		req2.OnDelta = (&liveReply{show: show, tool: toolName}).delta
	}
	req2.Messages = append(req2.Messages, provider.Message{Role: "assistant", Content: resp1.Text})
	req2.Messages = append(req2.Messages, provider.Message{
		Role:    "user",
		Content: "Fill arguments for tool " + toolName + " as JSON only.",
	})
	req2.ResponseFormat, err = structuredFormat(Step2Schema(spec.Parameters), in.StructuredOutput)
	if err != nil {
		return Outcome{}, provider.Response{}, err
	}
	resp2, err := completeWithConstraintRetry(ctx, p, req2)
	if err != nil {
		return Outcome{}, resp2, err
	}
	parseErr := fmt.Errorf("%w: two_step step2", ErrMalformed)
	if !in.DisableSalvage {
		salv, err := SalvageText(resp2.Text, toolName, spec)
		if err == nil {
			return Outcome{Calls: []provider.ToolCall{salv.Call}, Text: resp2.Text, Salvaged: salv.Salvaged}, resp2, nil
		}
		parseErr = fmt.Errorf("%w: two_step step2: %w", ErrMalformed, err)
	}
	if len(resp2.ToolCalls) > 0 {
		return Outcome{Calls: resp2.ToolCalls, Text: resp2.Text}, resp2, nil
	}
	return Outcome{}, resp2, parseErr
}

func structuredFormat(base provider.ResponseFormat, mode string) (provider.ResponseFormat, error) {
	switch strings.ToLower(strings.TrimSpace(mode)) {
	case "", "json_schema":
		return base, nil
	case "json_object":
		return provider.ResponseFormat{Kind: provider.FormatJSONObject, Name: base.Name}, nil
	case "none":
		return provider.ResponseFormat{}, nil
	default:
		return provider.ResponseFormat{}, fmt.Errorf("unsupported structured output %q", mode)
	}
}

func pickToolName(resp provider.Response, allowed map[string]tools.Spec) (string, error) {
	if len(resp.ToolCalls) == 1 {
		return resp.ToolCalls[0].Name, nil
	}
	name, _, err := SalvageStep1(resp.Text, allowed)
	return name, err
}

func activeSpecs(phase string, specs []tools.Spec) []tools.Spec {
	var out []tools.Spec
	for _, s := range specs {
		if err := tools.CheckPhase(phase, s.Name); err == nil {
			out = append(out, s)
		}
	}
	return out
}

func completeWithConstraintRetry(ctx context.Context, p provider.Provider, req provider.Request) (provider.Response, error) {
	resp, err := p.Complete(ctx, req)
	if err == nil {
		return resp, nil
	}
	if api, ok := err.(*provider.APIError); ok && api.Kind == provider.APIErrorConstraintRejected {
		req.ResponseFormat = DowngradeFormat(req.ResponseFormat)
		req = withProtocolCall(req, req.Call.Role+"_constraint_retry", "constraint-retry")
		return p.Complete(ctx, req)
	}
	return resp, err
}

func withProtocolCall(req provider.Request, role, suffix string) provider.Request {
	req.Call.Role = role
	if req.Call.CallID != "" {
		req.Call.CallID += "-" + suffix
	}
	return req
}
