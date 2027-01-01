package director

import (
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// DefaultInteractiveMaxToolRounds is the per-goal cap for an interactive
// session when neither config nor a flag sets one.
const DefaultInteractiveMaxToolRounds = 100

// SessionCaps are per-goal limits from muxon.toml defaults.
type SessionCaps struct {
	MaxToolRounds            int
	MaxVerifyAttempts        int
	TokenBudget              int
	MaxEscalations           int
	MaxOutputTokens          int
	CostBudgetUSD            float64
	EscalateAfterVerifyFails int
}

// DefaultCaps returns spec defaults.
func DefaultCaps() SessionCaps {
	return SessionCaps{
		MaxToolRounds:            40,
		MaxVerifyAttempts:        6,
		TokenBudget:              2_000_000,
		MaxEscalations:           1,
		MaxOutputTokens:          4096,
		EscalateAfterVerifyFails: 2,
	}
}

// Budget tracks remaining token budget for the goal.
type Budget struct {
	Caps         SessionCaps
	Remaining    int
	Compacted    bool
	CostSpentUSD float64
}

// ResolveCaps applies defaults, then user config, then a flag override.
// Interactive runs use DefaultInteractiveMaxToolRounds when nothing else sets the cap.
func ResolveCaps(interactive bool, cfgCaps SessionCaps, maxRounds int, uc config.UserConfig) SessionCaps {
	caps := cfgCaps
	fromDefault := false
	if caps.MaxToolRounds == 0 {
		caps = DefaultCaps()
		fromDefault = true
	}
	if uc.Session.MaxToolRounds > 0 && maxRounds == 0 {
		caps.MaxToolRounds = uc.Session.MaxToolRounds
		fromDefault = false
	}
	if uc.Session.TokenBudget > 0 {
		caps.TokenBudget = uc.Session.TokenBudget
	}
	if uc.Session.CostBudgetUSD > 0 && caps.CostBudgetUSD == 0 {
		caps.CostBudgetUSD = uc.Session.CostBudgetUSD
	}
	if uc.Session.MaxEscalations != nil {
		caps.MaxEscalations = max(0, *uc.Session.MaxEscalations)
	}
	if uc.Session.EscalateAfterVerifyFails > 0 {
		caps.EscalateAfterVerifyFails = uc.Session.EscalateAfterVerifyFails
	}
	if maxRounds > 0 {
		caps.MaxToolRounds = maxRounds
		fromDefault = false
	}
	if interactive && fromDefault {
		caps.MaxToolRounds = DefaultInteractiveMaxToolRounds
	}
	return caps
}

// outputCap returns the model's own output cap, or the session cap when it has none.
func outputCap(caps SessionCaps, model *config.ModelDef) int {
	if model.Capabilities.MaxOutput > 0 {
		return model.Capabilities.MaxOutput
	}
	return caps.MaxOutputTokens
}

// NewBudget creates a budget tracker.
func NewBudget(caps SessionCaps) Budget {
	if caps.TokenBudget <= 0 {
		caps.TokenBudget = DefaultCaps().TokenBudget
	}
	return Budget{Caps: caps, Remaining: caps.TokenBudget}
}

// FitsModelCall reports whether estimated input plus the output cap fits.
func (b *Budget) FitsModelCall(estimatedInput, maxOutput int) bool {
	return estimatedInput+maxOutput <= b.Remaining
}

// Charge subtracts what a model call used. Cached input is free, because each call sends
// the whole conversation again. All input counts if the provider reports no cached tokens.
func (b *Budget) Charge(u provider.Usage) {
	b.Remaining -= max(u.InputTokens-max(u.CachedTokens, 0), 0) + u.OutputTokens
}

func (b *Budget) tokenLimit() string {
	return fmt.Sprintf("token limit of %d per goal (token_budget)", b.Caps.TokenBudget)
}

func (b *Budget) costLimit() string {
	return fmt.Sprintf("cost limit of $%g per goal (cost_budget_usd)", b.Caps.CostBudgetUSD)
}

// FitsCost reports whether estimated dollars fit the session cost cap.
func (b *Budget) FitsCost(estimateUSD float64) bool {
	if b.Caps.CostBudgetUSD <= 0 {
		return true
	}
	return b.CostSpentUSD+estimateUSD <= b.Caps.CostBudgetUSD
}

// ChargeCost adds USD to the running total.
func (b *Budget) ChargeCost(usd float64) {
	if usd > 0 {
		b.CostSpentUSD += usd
	}
}

// RemainingCostUSD returns dollars left when a cap is set.
func (b *Budget) RemainingCostUSD() float64 {
	if b.Caps.CostBudgetUSD <= 0 {
		return 0
	}
	return b.Caps.CostBudgetUSD - b.CostSpentUSD
}
