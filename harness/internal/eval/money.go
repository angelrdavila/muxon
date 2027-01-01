package eval

import (
	"context"
	"errors"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

// errRunBudget ends a trial because the money of the whole run is spent, so it
// says nothing about the model.
var errRunBudget = errors.New("the run's budget is spent")

// runMoney counts what every trial of a run spends, call by call. A limit of
// zero means none.
type runMoney struct {
	mu    sync.Mutex
	limit float64
	spent float64
}

func (m *runMoney) usedUp() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.limit > 0 && m.spent >= m.limit
}

// watch counts the cost of each model call, then passes the event on.
func (m *runMoney) watch(next func(observability.Event)) func(observability.Event) {
	return func(ev observability.Event) {
		if ev.Type == "model.call" {
			m.mu.Lock()
			m.spent += ev.CostUSD
			m.mu.Unlock()
		}
		if next != nil {
			next(ev)
		}
	}
}

// budgetProvider makes no more calls once the run's money is spent. Calls that
// are running then still finish, so a run can go over by one call per trial.
type budgetProvider struct {
	provider.Provider
	money *runMoney
}

// Complete implements provider.Provider.
func (p *budgetProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if p.money.usedUp() {
		return provider.Response{}, errRunBudget
	}
	return p.Provider.Complete(ctx, req)
}

// Stream implements provider.Provider.
func (p *budgetProvider) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	if p.money.usedUp() {
		return nil, errRunBudget
	}
	return p.Provider.Stream(ctx, req)
}

// priceGuard returns the session budget of a trial. Only a model without a price
// gets one, because the session then refuses to start instead of spending an
// amount nobody can count.
func (s *basketState) priceGuard(modelID string) float64 {
	if s.opt.BudgetUSD <= 0 {
		return 0
	}
	model, err := resolveArmModel(s.manifest, modelID)
	if err != nil {
		return s.opt.BudgetUSD
	}
	if _, known := router.CostUSD(router.RatesFromModel(model), provider.Usage{}); known {
		return 0
	}
	return s.opt.BudgetUSD
}
