package ollama

import (
	"encoding/json"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

type chatRequest struct {
	Model    string        `json:"model"`
	Messages []chatMessage `json:"messages"`
	Tools    []toolWire    `json:"tools,omitempty"`
	Format   any           `json:"format,omitempty"`
	Stream   bool          `json:"stream"`
	// Truncate is false so that a prompt over the window is an error.
	Truncate bool    `json:"truncate"`
	Options  options `json:"options"`
}

type options struct {
	NumCtx     int `json:"num_ctx,omitempty"`
	NumPredict int `json:"num_predict,omitempty"`
}

type chatMessage struct {
	Role      string         `json:"role"`
	Content   string         `json:"content"`
	Images    []string       `json:"images,omitempty"`
	Thinking  string         `json:"thinking,omitempty"`
	ToolCalls []toolCallWire `json:"tool_calls,omitempty"`
	ToolName  string         `json:"tool_name,omitempty"`
	// ToolCallID links a tool result to its call.
	ToolCallID string `json:"tool_call_id,omitempty"`
}

type toolCallWire struct {
	ID       string `json:"id,omitempty"`
	Function struct {
		Name      string          `json:"name"`
		Arguments json.RawMessage `json:"arguments"`
	} `json:"function"`
}

type toolWire struct {
	Type     string     `json:"type"`
	Function toolFnWire `json:"function"`
}

type toolFnWire struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters"`
}

type chatResponse struct {
	Message     chatMessage `json:"message"`
	DoneReason  string      `json:"done_reason"`
	PromptCount *int        `json:"prompt_eval_count"`
	CachedCount *int        `json:"prompt_eval_cached_count"`
	OutputCount *int        `json:"eval_count"`
}

func (c *Client) chatRequest(req provider.Request) chatRequest {
	wire := chatRequest{
		Model: req.ModelID, Messages: make([]chatMessage, 0, len(req.Messages)),
		Options: options{NumCtx: c.ContextWindow, NumPredict: req.MaxOutputTokens},
	}
	for _, msg := range provider.ImagesAfterResults(req.Messages) {
		out := chatMessage{Role: msg.Role, Content: msg.Content, ToolName: msg.Name, ToolCallID: msg.ToolCallID}
		for _, image := range msg.Sendable() {
			out.Images = append(out.Images, image.Base64())
		}
		for _, call := range msg.ToolCalls {
			wireCall := toolCallWire{ID: call.ID}
			wireCall.Function.Name = call.Name
			wireCall.Function.Arguments = objectArgs(call.Arguments)
			out.ToolCalls = append(out.ToolCalls, wireCall)
		}
		wire.Messages = append(wire.Messages, out)
	}
	for _, tool := range req.Tools {
		wire.Tools = append(wire.Tools, toolWire{Type: "function", Function: toolFnWire{
			Name: tool.Name, Description: tool.Description, Parameters: tool.Parameters,
		}})
	}
	switch {
	case req.ResponseFormat.Kind == provider.FormatJSONSchema && req.ResponseFormat.Schema != nil:
		wire.Format = req.ResponseFormat.Schema
	case req.ResponseFormat.Kind == provider.FormatJSONSchema, req.ResponseFormat.Kind == provider.FormatJSONObject:
		wire.Format = "json"
	}
	return wire
}

// objectArgs returns args if they are a JSON object, the only kind Ollama
// accepts. Anything else is kept as text in one.
func objectArgs(args json.RawMessage) json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal(args, &object) == nil && object != nil {
		return args
	}
	wrapped, err := json.Marshal(map[string]string{"invalid_arguments": string(args)})
	if err != nil {
		return json.RawMessage(`{}`)
	}
	return wrapped
}

func (r chatResponse) response() provider.Response {
	out := provider.Response{Text: r.Message.Content, Reasoning: r.Message.Thinking, FinishReason: r.DoneReason, Usage: r.usage()}
	for _, call := range r.Message.ToolCalls {
		out.ToolCalls = append(out.ToolCalls, provider.ToolCall{ID: call.ID, Name: call.Function.Name, Arguments: call.Function.Arguments})
	}
	if len(out.ToolCalls) > 0 && out.FinishReason == "stop" {
		out.FinishReason = "tool_calls"
	}
	return out
}

func (r chatResponse) usage() provider.Usage {
	usage := provider.Usage{
		Present:  r.PromptCount != nil || r.OutputCount != nil,
		Complete: r.PromptCount != nil && r.OutputCount != nil,
		Fields: provider.UsageFields{
			InputTokens: r.PromptCount != nil, OutputTokens: r.OutputCount != nil, CachedTokens: r.CachedCount != nil,
		},
	}
	if r.PromptCount != nil {
		usage.InputTokens = *r.PromptCount
	}
	if r.OutputCount != nil {
		usage.OutputTokens = *r.OutputCount
	}
	if r.CachedCount != nil {
		usage.CachedTokens = *r.CachedCount
	}
	return usage
}
