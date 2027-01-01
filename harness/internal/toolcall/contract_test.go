package toolcall

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

type recordingProvider struct {
	resps    []provider.Response
	i        int
	requests []provider.Request
}

func (p *recordingProvider) Complete(_ context.Context, req provider.Request) (provider.Response, error) {
	p.requests = append(p.requests, req)
	if p.i >= len(p.resps) {
		return provider.Response{}, context.Canceled
	}
	resp := p.resps[p.i]
	p.i++
	return resp, nil
}

func (p *recordingProvider) Stream(context.Context, provider.Request) (provider.Stream, error) {
	return nil, context.Canceled
}

func readSpec() tools.Spec {
	return tools.Spec{
		Name:       "read",
		Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"start_line":{"type":"integer"},"end_line":{"type":"integer"}},"required":["path"]}`),
	}
}

func TestTwoStepContractTable(t *testing.T) {
	cases := []struct {
		name     string
		step1    string
		step2    string
		wantCall bool
		wantSalv bool
	}{
		{name: "fenced trailing comma", step1: `{"tool":"read"}`, step2: "```json\n{\"path\":\"a.go\",}\n```", wantCall: true, wantSalv: true},
		{name: "prose with json", step1: `I will read. {"tool":"read"}`, step2: `Here: {"path":"a.go"}`, wantCall: true, wantSalv: true},
		{name: "missing required field", step1: `{"tool":"read"}`, step2: `{"start_line":1}`},
		{name: "unknown tool", step1: `{"tool":"rm_rf"}`},
		{name: "no json", step1: `I cannot help`, step2: `nope`},
		{name: "wrong type is accepted then repaired by tool", step1: `{"tool":"read"}`, step2: `{"path":42}`, wantCall: true, wantSalv: true},
	}
	specs := []tools.Spec{readSpec()}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := &recordingProvider{resps: []provider.Response{{Text: tc.step1}, {Text: tc.step2}}}
			out, _, err := NextTwoStep(context.Background(), p, provider.Request{}, TwoStepInput{
				Protocol: "two_step", Phase: tools.PhaseEditing, Specs: specs,
			})
			if tc.wantCall {
				if err != nil || len(out.Calls) != 1 || out.Calls[0].Name != "read" {
					t.Fatalf("calls = %+v err = %v, want one read", out.Calls, err)
				}
				if out.Salvaged != tc.wantSalv {
					t.Fatalf("salvaged = %t, want %t", out.Salvaged, tc.wantSalv)
				}
			} else if err == nil {
				t.Fatalf("expected error, got %+v", out)
			}
		})
	}
}

func TestSalvageToggleChangesOutcome(t *testing.T) {
	specs := []tools.Spec{readSpec()}
	responses := []provider.Response{{Text: `{"tool":"read"}`}, {Text: "```json\n{\"path\":\"a.go\",}\n```"}}
	enabled := &recordingProvider{resps: append([]provider.Response(nil), responses...)}
	out, _, err := NextTwoStep(context.Background(), enabled, provider.Request{}, TwoStepInput{
		Protocol: "two_step", Phase: tools.PhaseEditing, Specs: specs,
	})
	if err != nil || len(out.Calls) != 1 || !out.Salvaged {
		t.Fatalf("salvage enabled: calls = %+v err = %v", out.Calls, err)
	}
	disabled := &recordingProvider{resps: append([]provider.Response(nil), responses...)}
	if _, _, err := NextTwoStep(context.Background(), disabled, provider.Request{}, TwoStepInput{
		Protocol: "two_step", Phase: tools.PhaseEditing, Specs: specs, DisableSalvage: true,
	}); err == nil {
		t.Fatal("salvage disabled still recovered malformed arguments")
	}
}

func TestStructuredOutputModesChangeRequests(t *testing.T) {
	specs := []tools.Spec{readSpec()}
	cases := []struct {
		mode string
		want provider.ResponseFormatKind
	}{
		{mode: "", want: provider.FormatJSONSchema},
		{mode: "json_schema", want: provider.FormatJSONSchema},
		{mode: "json_object", want: provider.FormatJSONObject},
		{mode: "none", want: ""},
	}
	for _, tc := range cases {
		t.Run(tc.mode, func(t *testing.T) {
			p := &recordingProvider{resps: []provider.Response{{Text: `{"tool":"read"}`}, {Text: `{"path":"a.go"}`}}}
			_, _, err := NextTwoStep(context.Background(), p, provider.Request{}, TwoStepInput{
				Protocol: "two_step", Phase: tools.PhaseEditing, Specs: specs, StructuredOutput: tc.mode,
			})
			if err != nil {
				t.Fatal(err)
			}
			if len(p.requests) < 2 {
				t.Fatalf("requests = %d", len(p.requests))
			}
			for _, req := range p.requests {
				if req.ResponseFormat.Kind != tc.want {
					t.Fatalf("mode %q request format = %q, want %q", tc.mode, req.ResponseFormat.Kind, tc.want)
				}
			}
		})
	}
	if _, _, err := NextTwoStep(context.Background(), &recordingProvider{}, provider.Request{}, TwoStepInput{
		Protocol: "two_step", Phase: tools.PhaseEditing, Specs: specs, StructuredOutput: "xml",
	}); err == nil || !strings.Contains(err.Error(), "unsupported structured output") {
		t.Fatalf("err = %v, want unsupported structured output", err)
	}
}
