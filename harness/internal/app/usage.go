package app

import (
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// Usage is what the model calls of a session used.
type Usage struct {
	InputTokens, CachedTokens, OutputTokens int

	// CostUSD is the cost of the calls with a known price. Unpriced counts the others.
	CostUSD  float64
	Unpriced int

	// Model did the last call that carried the conversation. ContextTokens is how much
	// of its ContextWindow the conversation took. It is an estimate if the provider did
	// not report it.
	Model                        string
	ContextTokens, ContextWindow int
	// ContextSent is what filled the context before the reply of that call, which took
	// ContextReply tokens.
	ContextSent  observability.ContextParts
	ContextReply int
}

// Add counts a model call. It ignores the other events.
func (u *Usage) Add(ev observability.Event) {
	if ev.Type != "model.call" {
		return
	}
	u.InputTokens += ev.InputTokens
	u.CachedTokens += ev.CachedTokens
	u.OutputTokens += ev.OutputTokens
	u.CostUSD += ev.CostUSD
	used := ev.InputTokens + ev.OutputTokens
	if !ev.CostKnown && (used > 0 || ev.Outcome == string(provider.CallOutcomeSuccess)) {
		u.Unpriced++
	}
	if ev.InputTokens == 0 && ev.Outcome == string(provider.CallOutcomeSuccess) {
		used += ev.ContextParts.Total()
	}
	if ev.ContextWindow > 0 && used > 0 {
		u.Model, u.ContextTokens, u.ContextWindow = ev.ModelID, used, ev.ContextWindow
		u.ContextSent, u.ContextReply = ev.ContextParts, ev.OutputTokens
	}
}

// Cost says what the calls cost. It never shows an unknown price as zero.
func (u Usage) Cost() string {
	cost := fmt.Sprintf("$%.2f", u.CostUSD)
	if u.CostUSD > 0 && u.CostUSD < 0.01 {
		cost = "under $0.01"
	}
	switch {
	case u.Unpriced == 0:
		return cost
	case u.CostUSD == 0:
		return "cost unknown"
	default:
		return cost + " and unknown"
	}
}

// Tokens says how many tokens the calls used.
func (u Usage) Tokens() string {
	return fmt.Sprintf("%s in (%s cached) / %s out", FormatTokens(u.InputTokens), FormatTokens(u.CachedTokens), FormatTokens(u.OutputTokens))
}

// FormatTokens shortens a number of tokens, such as 12.3k.
func FormatTokens(n int) string {
	switch {
	case n >= 999_950:
		return fmt.Sprintf("%.1fM", float64(n)/1_000_000)
	case n >= 1000:
		return fmt.Sprintf("%.1fk", float64(n)/1000)
	default:
		return fmt.Sprint(n)
	}
}
