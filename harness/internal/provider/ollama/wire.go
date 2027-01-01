package ollama

import (
	"encoding/json"
	"strings"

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

func (c *Client) chatRequest(req provider.Request, origin provider.Origin) chatRequest {
	wire := chatRequest{
		Model: req.ModelID, Messages: make([]chatMessage, 0, len(req.Messages)),
		Options: options{NumCtx: c.ContextWindow, NumPredict: req.MaxOutputTokens}, Stream: true,
	}
	for _, msg := range provider.ImagesAfterResults(req.Messages) {
		out := chatMessage{Role: msg.Role, Content: msg.Content, ToolName: msg.Name, ToolCallID: msg.ToolCallID, Thinking: carriedThinking(msg, origin)}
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

// carry keeps the thinking of a reply for the next requests. The template of a model decides
// which of it the model sees again.
func carry(thinking string) json.RawMessage {
	if thinking == "" {
		return nil
	}
	data, err := json.Marshal(thinking)
	if err != nil {
		return nil
	}
	return data
}

func carriedThinking(msg provider.Message, origin provider.Origin) string {
	var thinking string
	if data := provider.OpenReplay(msg.Replay, origin); len(data) == 0 || json.Unmarshal(data, &thinking) != nil {
		return ""
	}
	return thinking
}

// streamedReply puts the pieces of a reply together.
type streamedReply struct {
	last           chatResponse
	text, thinking strings.Builder
	calls          []toolCallWire
}

func (r *streamedReply) add(piece chatResponse, onDelta func(provider.Delta)) {
	r.last = piece
	r.text.WriteString(piece.Message.Content)
	r.thinking.WriteString(piece.Message.Thinking)
	onDelta(provider.Delta{Text: piece.Message.Content, Reasoning: piece.Message.Thinking})
	for _, call := range piece.Message.ToolCalls {
		onDelta(provider.Delta{Tool: call.Function.Name})
		r.calls = append(r.calls, call)
	}
}

// whole returns the reply as it is without a stream. The last piece has the counts.
func (r *streamedReply) whole() chatResponse {
	out := r.last
	out.Message.Content, out.Message.Thinking, out.Message.ToolCalls = r.text.String(), r.thinking.String(), r.calls
	return out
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
