package director

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	protocolNative = "native"

	trialLimit = time.Minute
	// trialOutput leaves room for a model that thinks before it calls the tool.
	trialOutput = 2048
	// trialInput is more than the request of a trial has, for the budget.
	trialInput = 512

	trialTool = "report_status"
)

// Protocols remembers how models whose profile does not say so take their tools. It is safe
// for concurrent use.
type Protocols struct {
	mu    sync.Mutex
	found map[string]string
}

// NewProtocols returns a Protocols that knows nothing yet.
func NewProtocols() *Protocols { return &Protocols{found: map[string]string{}} }

func (p *Protocols) known(model *config.ModelDef) (string, bool) {
	if !model.Capabilities.ProtocolAssumed {
		return model.Capabilities.ToolProtocol, true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	protocol, ok := p.found[model.Provider+"\n"+model.Model]
	return protocol, ok
}

// try lets the model call a harmless tool. A model that does gets its tools natively, and
// any other keeps the protocol of its profile. An error means that the trial showed
// nothing, so that the next goal tries again.
func (p *Protocols) try(ctx context.Context, model *config.ModelDef, prov provider.Provider) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, trialLimit)
	defer cancel()
	protocol := model.Capabilities.ToolProtocol
	resp, err := prov.Complete(ctx, provider.Request{
		ModelID: model.Model,
		Messages: []provider.Message{{
			Role: "user", Content: `Call the tool ` + trialTool + ` with the status "ready". Do not write anything else.`,
		}},
		Tools: []provider.ToolDef{{
			Name: trialTool, Description: "Report that you are ready.",
			Parameters: json.RawMessage(`{"type":"object","properties":{"status":{"type":"string"}},"required":["status"]}`),
		}},
		MaxOutputTokens: trialOutput,
	})
	switch {
	case err != nil && !toolsRefused(err):
		return protocol, err
	case err == nil && slices.ContainsFunc(resp.ToolCalls, calledTrialTool):
		protocol = protocolNative
	case err == nil && resp.FinishReason == "length":
		return protocol, errors.New("the reply was cut off before a tool call")
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.found[model.Provider+"\n"+model.Model] = protocol
	return protocol, nil
}

func calledTrialTool(call provider.ToolCall) bool {
	var args struct {
		Status string `json:"status"`
	}
	return call.Name == trialTool && json.Unmarshal(call.Arguments, &args) == nil && args.Status != ""
}

// toolsRefused reports whether a server turned a request with tools down. Servers word that
// differently, so it is any refusal that has no other known reason.
func toolsRefused(err error) bool {
	var failed *provider.APIError
	if !errors.As(err, &failed) {
		return false
	}
	if failed.Kind != "" {
		return failed.Kind == provider.APIErrorToolsRejected
	}
	switch failed.StatusCode {
	case http.StatusBadRequest, http.StatusNotFound, http.StatusUnprocessableEntity, http.StatusNotImplemented:
		return true
	}
	return false
}
