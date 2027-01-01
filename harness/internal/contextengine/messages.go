package contextengine

import (
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// AppendToolResult adds a tool result with its pictures.
func AppendToolResult(msgs []provider.Message, callID, name, text string, images ...provider.Image) []provider.Message {
	msgs = append(msgs, provider.Message{
		Role:       "tool",
		ToolCallID: callID,
		Name:       name,
		Content:    text,
		Images:     images,
	})
	return msgs
}

// WithoutPictures returns msg without its pictures, and tells the model why.
func WithoutPictures(msg provider.Message, why string) provider.Message {
	if len(msg.Images) > 0 {
		msg.Images = nil
		msg.Content = strings.TrimSpace(msg.Content + "\n[No picture here: " + why + "]")
	}
	return msg
}

// AppendAssistantToolCalls records assistant tool calls in history.
func AppendAssistantToolCalls(msgs []provider.Message, calls []provider.ToolCall) []provider.Message {
	msgs = append(msgs, provider.Message{
		Role:      "assistant",
		ToolCalls: calls,
	})
	return msgs
}
