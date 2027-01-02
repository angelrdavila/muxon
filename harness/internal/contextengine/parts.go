package contextengine

import (
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// ConversationParts estimates what the messages of a conversation take.
func ConversationParts(msgs []provider.Message) observability.ContextParts {
	var parts observability.ContextParts
	for _, m := range msgs {
		if m.Role == "tool" {
			parts.ToolUse += ApproxTokens(m.Content)
		} else {
			parts.Conversation += ApproxTokens(m.Content)
		}
		for _, call := range m.ToolCalls {
			parts.ToolUse += ApproxTokens(call.Name) + ApproxTokens(string(call.Arguments))
		}
		parts.Pictures += imageTokens(m.Images)
	}
	return parts
}

func toolDefTokens(defs []provider.ToolDef) int {
	total := 0
	for _, def := range defs {
		total += ApproxTokens(def.Name) + ApproxTokens(def.Description) + ApproxTokens(string(def.Parameters))
	}
	return total
}
