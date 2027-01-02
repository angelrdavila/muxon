package director

import (
	"context"
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

type callAccounting struct {
	rates router.Rates
	// served holds the prices of models that a muxon-server may choose itself.
	served map[string]router.Rates
	budget *Budget
	totals *observability.UsageTotals
	// window is the context window of the model that does the work. It is nil for
	// calls that do not carry the conversation.
	window func() int
	// parts is what fills the context of the present call. It is used only with window.
	parts  func() observability.ContextParts
	write  func(observability.Event) error
	notify func(observability.Event)
}

func (a *callAccounting) record(record provider.CallRecord) error {
	rates := a.rates
	if served, ok := a.served[record.ServedModel]; ok {
		rates = served
	}
	listCost, listKnown := router.CostUSD(rates, record.Usage)
	enforcementCost, enforcementKnown := router.EnforcementCostUSD(rates, record.Usage)
	a.totals.AddCost(record.Usage, listCost, listKnown, enforcementCost, enforcementKnown)
	a.budget.Charge(record.Usage)
	a.budget.ChargeCost(enforcementCost)
	event := observability.CallRecordEvent(record)
	if enforcementKnown {
		event.CostUSD = enforcementCost
	}
	event.CostKnown = enforcementKnown && (rates.Free || record.Usage.Present)
	if a.window != nil {
		event.ContextWindow, event.ContextParts = a.window(), a.parts()
	}
	if err := a.write(event); err != nil {
		return err
	}
	if a.notify != nil {
		a.notify(event)
	}
	return nil
}

// servedRates returns the prices of a provider's models by the names it uses.
func servedRates(m *config.Manifest, providerID string) map[string]router.Rates {
	if !m.Providers[providerID].MuxonServer {
		return nil
	}
	out := map[string]router.Rates{}
	for i := range m.Models {
		if m.Models[i].Provider == providerID {
			out[m.Models[i].Model] = router.RatesFromModel(&m.Models[i])
		}
	}
	return out
}

type accountingProvider struct {
	base       provider.Provider
	accounting *callAccounting
	identity   provider.CallIdentity
	sequence   *int
}

type countingCallRecorder struct {
	base  *callAccounting
	count *int
}

func (r countingCallRecorder) RecordCall(record provider.CallRecord) error {
	*r.count = *r.count + 1
	return r.base.record(record)
}

func (p *accountingProvider) attach(req *provider.Request, recorder provider.CallRecorder) {
	if req.Call.RequestID == "" {
		req.Call.RequestID = p.identity.RequestID
	}
	if req.Call.CellID == "" {
		req.Call.CellID = p.identity.CellID
	}
	if req.Call.Role == "" {
		req.Call.Role = p.identity.Role
	}
	if req.Call.CallID == "" {
		*p.sequence = *p.sequence + 1
		req.Call.CallID = fmt.Sprintf("%s-%03d", req.Call.Role, *p.sequence)
	}
	req.CallRecorder = recorder
}

func (p *accountingProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	count := 0
	p.attach(&req, countingCallRecorder{base: p.accounting, count: &count})
	resp, err := p.base.Complete(ctx, req)
	if count == 0 {
		record := provider.CallRecord{
			CallIdentity:       req.Call,
			Attempt:            1,
			ModelID:            req.ModelID,
			Outcome:            provider.CallOutcomeSuccess,
			ProviderResponseID: resp.ResponseID,
			FinishReason:       resp.FinishReason,
			Usage:              legacyResponseUsage(resp.Usage),
		}
		if err != nil {
			record.Outcome = provider.CallOutcomeFailure
			record.Error = err.Error()
		}
		if recordErr := p.accounting.record(record); recordErr != nil {
			return resp, recordErr
		}
	}
	return resp, err
}

func legacyResponseUsage(u provider.Usage) provider.Usage {
	u.Present = true
	u.Complete = true
	u.Fields.InputTokens = true
	u.Fields.OutputTokens = true
	return u
}

func (p *accountingProvider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	count := 0
	p.attach(&req, countingCallRecorder{base: p.accounting, count: &count})
	return p.base.Stream(ctx, req)
}
