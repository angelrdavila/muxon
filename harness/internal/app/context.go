package app

import (
	"fmt"
	"math"

	"github.com/angelrdavila/muxon/harness/internal/observability"
)

// ContextUnknown says why there is nothing to tell about the context yet.
const ContextUnknown = "The context shows after the next reply of the model."

// ContextEstimated says how exact [Usage.ContextParts] is.
const ContextEstimated = "The parts are estimates."

// ContextPart is one kind of content in the context of the model.
type ContextPart struct {
	Name   string
	Tokens int
}

// ContextParts says what filled the context in the last call that carried the conversation.
// It has every kind, also those that took nothing, always in the same order. The sizes are
// estimates that are scaled to add up to ContextTokens.
func (u Usage) ContextParts() []ContextPart {
	p := u.ContextSent
	parts := []ContextPart{
		{"Conversation", p.Conversation},
		{"Tool calls and results", p.ToolUse},
		{"Pictures", p.Pictures},
		{"Project instructions", p.Instructions},
		{"Map of the code", p.RepoMap},
		{"Skills", p.Skills},
		{"Tool descriptions", p.Tools},
		{"Rules of muxon", p.Rules},
	}
	total, sent := p.Total(), u.ContextTokens-u.ContextReply
	if total > 0 {
		before, scaled := 0, 0
		for i := range parts {
			before += parts[i].Tokens
			upTo := int(math.Round(float64(before) * float64(sent) / float64(total)))
			parts[i].Tokens, scaled = upTo-scaled, upTo
		}
	}
	return append(parts, ContextPart{"Latest reply", u.ContextReply})
}

// ContextShare is how much of the context window is full, from 0 to 1.
func (u Usage) ContextShare() float64 {
	if u.ContextWindow <= 0 {
		return 0
	}
	return min(float64(u.ContextTokens)/float64(u.ContextWindow), 1)
}

// ContextSummary says how full the context window is.
func (u Usage) ContextSummary() string {
	if u.ContextWindow <= 0 {
		return ContextUnknown
	}
	return fmt.Sprintf("%s of %s tokens (%s)", FormatTokens(u.ContextTokens), FormatTokens(u.ContextWindow), FormatShare(u.ContextShare()))
}

// ShowContext takes over what a model call tells about the context, without counting the
// call. It ignores events that tell nothing.
func (u *Usage) ShowContext(ev observability.Event) {
	used := ev.ContextTokens()
	if used == 0 {
		return
	}
	u.Model, u.ContextTokens, u.ContextWindow = ev.ModelID, used, ev.ContextWindow
	u.ContextSent, u.ContextReply = ev.ContextParts, ev.OutputTokens
}

// ForgetContext is for when the conversation starts over.
func (u *Usage) ForgetContext() {
	u.Model, u.ContextTokens, u.ContextWindow = "", 0, 0
	u.ContextSent, u.ContextReply = observability.ContextParts{}, 0
}

// FormatShare writes a share of a whole as a percentage. It never shows something as 0%.
func FormatShare(share float64) string {
	if share > 0 && share < 0.01 {
		return "under 1%"
	}
	return fmt.Sprintf("%.0f%%", share*100)
}
