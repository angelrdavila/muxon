package observability

import "github.com/angelrdavila/muxon/harness/internal/provider"

// ContextParts is what filled the context of a model call, in estimated tokens.
type ContextParts struct {
	// Rules are the system prompt of muxon and its notes for the turn.
	Rules int `json:"rules,omitempty"`
	// Tools are the descriptions of the tools.
	Tools int `json:"tools,omitempty"`
	// Instructions are those of the project, such as AGENTS.md.
	Instructions int `json:"instructions,omitempty"`
	// Skills are the list of skills and the text of the loaded ones.
	Skills  int `json:"skills,omitempty"`
	RepoMap int `json:"repo_map,omitempty"`
	// Conversation is what the user and the model wrote.
	Conversation int `json:"conversation,omitempty"`
	// ToolUse is the calls of tools and their results.
	ToolUse  int `json:"tool_use,omitempty"`
	Pictures int `json:"pictures,omitempty"`
}

// Total is the sum of the parts.
func (p ContextParts) Total() int {
	return p.Rules + p.Tools + p.Instructions + p.Skills + p.RepoMap + p.Conversation + p.ToolUse + p.Pictures
}

// ContextTokens is how much of its ContextWindow the conversation took in a model call. It
// is an estimate if the provider did not report it, and 0 if the event does not tell.
func (ev Event) ContextTokens() int {
	if ev.Type != "model.call" || ev.ContextWindow <= 0 {
		return 0
	}
	used := ev.InputTokens + ev.OutputTokens
	if ev.InputTokens == 0 && ev.Outcome == string(provider.CallOutcomeSuccess) {
		used += ev.ContextParts.Total()
	}
	return used
}
