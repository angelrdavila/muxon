package anthropic

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

type messagesRequest struct {
	Model     string    `json:"model"`
	MaxTokens int       `json:"max_tokens"`
	System    []block   `json:"system,omitempty"`
	Messages  []message `json:"messages"`
	Tools     []tool    `json:"tools,omitempty"`
}

type message struct {
	Role    string  `json:"role"`
	Content []block `json:"content"`
}

type block struct {
	Type      string          `json:"type"`
	Text      string          `json:"text,omitempty"`
	ID        string          `json:"id,omitempty"`
	Name      string          `json:"name,omitempty"`
	Input     json.RawMessage `json:"input,omitempty"`
	ToolUseID string          `json:"tool_use_id,omitempty"`
	// Content is a text, or a list of blocks.
	Content      any           `json:"content,omitempty"`
	Source       *source       `json:"source,omitempty"`
	CacheControl *cacheControl `json:"cache_control,omitempty"`
}

type source struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type"`
	Data      string `json:"data"`
}

type cacheControl struct {
	Type string `json:"type"`
}

type tool struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	InputSchema json.RawMessage `json:"input_schema"`
}

// encoder turns normalized history into Messages API turns. Tool call ids are
// renumbered because history can hold ids from another provider or repeated
// salvage ids, and the API rejects both.
type encoder struct {
	nativeTools bool
	system      []block
	messages    []message
	ids         map[string]string
	calls       int
}

func encodeRequest(req provider.Request) ([]byte, error) {
	enc := encoder{nativeTools: len(req.Tools) > 0, ids: map[string]string{}}
	for _, msg := range req.Messages {
		enc.addMessage(msg)
	}
	if len(enc.messages) == 0 || enc.messages[0].Role != "user" {
		first := message{Role: "user", Content: []block{{Type: "text", Text: "Continue."}}}
		enc.messages = append([]message{first}, enc.messages...)
	}
	enc.markCacheBoundaries()
	wire := messagesRequest{
		Model:     req.ModelID,
		MaxTokens: req.MaxOutputTokens,
		System:    enc.system,
		Messages:  enc.messages,
	}
	if wire.MaxTokens <= 0 {
		wire.MaxTokens = defaultMaxTokens
	}
	for _, def := range req.Tools {
		schema := def.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		wire.Tools = append(wire.Tools, tool{Name: def.Name, Description: def.Description, InputSchema: schema})
	}
	return json.Marshal(wire)
}

func (e *encoder) addMessage(msg provider.Message) {
	switch msg.Role {
	case "system":
		if strings.TrimSpace(msg.Content) != "" {
			e.system = append(e.system, block{Type: "text", Text: msg.Content})
		}
	case "assistant":
		e.addText("assistant", msg.Content)
		for _, call := range msg.ToolCalls {
			e.addToolCall(call)
		}
	case "tool":
		e.addToolResult(msg)
	default:
		e.addText("user", msg.Content)
		e.addImages(msg)
	}
}

func imageBlocks(msg provider.Message) []block {
	var blocks []block
	for _, image := range msg.Sendable() {
		blocks = append(blocks, block{Type: "image", Source: &source{Type: "base64", MediaType: image.MediaType, Data: image.Base64()}})
	}
	return blocks
}

func (e *encoder) addImages(msg provider.Message) {
	for _, image := range imageBlocks(msg) {
		e.addBlock("user", image)
	}
}

func (e *encoder) addText(role, text string) {
	if strings.TrimSpace(text) != "" {
		e.addBlock(role, block{Type: "text", Text: text})
	}
}

func (e *encoder) addBlock(role string, b block) {
	if n := len(e.messages); n > 0 && e.messages[n-1].Role == role {
		e.messages[n-1].Content = append(e.messages[n-1].Content, b)
		return
	}
	e.messages = append(e.messages, message{Role: role, Content: []block{b}})
}

func (e *encoder) addToolCall(call provider.ToolCall) {
	input := toolInput(call.Arguments)
	if !e.nativeTools {
		e.addText("assistant", fmt.Sprintf("Called %s with %s", call.Name, input))
		return
	}
	e.calls++
	id := fmt.Sprintf("call_%d", e.calls)
	e.ids[call.ID] = id
	e.addBlock("assistant", block{Type: "tool_use", ID: id, Name: call.Name, Input: input})
}

func (e *encoder) addToolResult(msg provider.Message) {
	id, ok := e.ids[msg.ToolCallID]
	if !ok {
		e.addText("user", fmt.Sprintf("Result of %s:\n%s", msg.Name, msg.Content))
		e.addImages(msg)
		return
	}
	result := block{Type: "tool_result", ToolUseID: id}
	switch images := imageBlocks(msg); {
	case len(images) > 0 && strings.TrimSpace(msg.Content) != "":
		result.Content = append([]block{{Type: "text", Text: msg.Content}}, images...)
	case len(images) > 0:
		result.Content = images
	case msg.Content != "":
		result.Content = msg.Content
	}
	e.addBlock("user", result)
}

// markCacheBoundaries caches the system prompt and everything before the last
// block. The context engine replaces that last block on every turn.
func (e *encoder) markCacheBoundaries() {
	ephemeral := &cacheControl{Type: "ephemeral"}
	if n := len(e.system); n > 0 {
		e.system[n-1].CacheControl = ephemeral
	}
	var previous, last *block
	for i := range e.messages {
		for j := range e.messages[i].Content {
			previous, last = last, &e.messages[i].Content[j]
		}
	}
	if previous != nil {
		previous.CacheControl = ephemeral
	}
}

func toolInput(args json.RawMessage) json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal(args, &object) != nil || object == nil {
		return json.RawMessage(`{}`)
	}
	return args
}

type messagesResponse struct {
	ID      string `json:"id"`
	Content []struct {
		Type  string          `json:"type"`
		Text  string          `json:"text"`
		ID    string          `json:"id"`
		Name  string          `json:"name"`
		Input json.RawMessage `json:"input"`
	} `json:"content"`
	StopReason  string `json:"stop_reason"`
	StopDetails *struct {
		Category string `json:"category"`
	} `json:"stop_details"`
	Usage *usageWire `json:"usage"`
}

type usageWire struct {
	InputTokens         *int `json:"input_tokens"`
	OutputTokens        *int `json:"output_tokens"`
	CacheReadTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationTokens *int `json:"cache_creation_input_tokens"`
}

// decodeResponse leaves thinking blocks out. The API ties each one to the exact
// prompt before it, and the context engine rebuilds that prompt every turn, so
// sending one back would fail the request.
func decodeResponse(data []byte) (provider.Response, error) {
	var wire messagesResponse
	if err := json.Unmarshal(data, &wire); err != nil {
		return provider.Response{}, fmt.Errorf("decode anthropic response: %w", err)
	}
	out := provider.Response{ResponseID: wire.ID, Usage: normalizeUsage(wire.Usage)}
	var text strings.Builder
	var calls []provider.ToolCall
	for _, item := range wire.Content {
		switch item.Type {
		case "text":
			text.WriteString(item.Text)
		case "tool_use":
			calls = append(calls, provider.ToolCall{ID: item.ID, Name: item.Name, Arguments: toolInput(item.Input)})
		}
	}
	out.Text = text.String()
	switch wire.StopReason {
	case "end_turn", "stop_sequence":
		out.FinishReason = "stop"
	case "tool_use":
		out.FinishReason = "tool_calls"
		out.ToolCalls = calls
	case "max_tokens":
		out.FinishReason = "length"
	default:
		out.FinishReason = wire.StopReason
		return out, stopError(wire)
	}
	return out, nil
}

func stopError(wire messagesResponse) error {
	err := &provider.APIError{
		StatusCode: 200,
		Message:    fmt.Sprintf("anthropic messages: stopped with %q", wire.StopReason),
	}
	if wire.StopReason == "model_context_window_exceeded" {
		err.Kind = provider.APIErrorContextLength
	}
	if wire.StopDetails != nil && wire.StopDetails.Category != "" {
		err.Message += " (" + wire.StopDetails.Category + ")"
	}
	return err
}

func normalizeUsage(u *usageWire) provider.Usage {
	if u == nil {
		return provider.Usage{}
	}
	cached, cacheWrite := count(u.CacheReadTokens), count(u.CacheCreationTokens)
	return provider.Usage{
		InputTokens:      count(u.InputTokens) + cached + cacheWrite,
		OutputTokens:     count(u.OutputTokens),
		CachedTokens:     cached,
		CacheWriteTokens: cacheWrite,
		Present:          true,
		Complete:         u.InputTokens != nil && u.OutputTokens != nil,
		Fields: provider.UsageFields{
			InputTokens:      u.InputTokens != nil,
			OutputTokens:     u.OutputTokens != nil,
			CachedTokens:     u.CacheReadTokens != nil,
			CacheWriteTokens: u.CacheCreationTokens != nil,
		},
	}
}

func count(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
