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
	Stream    bool      `json:"stream,omitempty"`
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
	// raw is a block that goes back exactly as it came.
	raw json.RawMessage
}

// MarshalJSON implements [json.Marshaler].
func (b block) MarshalJSON() ([]byte, error) {
	if b.raw != nil {
		return b.raw, nil
	}
	type plain block
	return json.Marshal(plain(b))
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
// salvage ids, and the API rejects both. A reply that goes back with its thinking keeps its
// own ids.
type encoder struct {
	nativeTools bool
	system      []block
	messages    []message
	ids         map[string]string
	calls       int
	origin      provider.Origin
	// prompt identifies what has been added so far.
	prompt digest
	// refused has the prompts whose thinking the server did not take back, and carried
	// those whose thinking is in this request.
	refused map[string]bool
	carried []string
}

// encoded is a request, and what its reply has to keep. See [carried].
type encoded struct {
	wire         messagesRequest
	prompt, lead string
	carried      []string
}

func encodeRequest(req provider.Request, origin provider.Origin, refused map[string]bool) encoded {
	enc := encoder{nativeTools: len(req.Tools) > 0, ids: map[string]string{}, origin: origin, refused: refused}
	tools := wireTools(req.Tools)
	enc.prompt = enc.prompt.add("tools", tools)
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
		Tools:     tools,
	}
	if wire.MaxTokens <= 0 {
		wire.MaxTokens = defaultMaxTokens
	}
	return encoded{wire: wire, prompt: enc.prompt.String(), lead: lead(req.Messages), carried: enc.carried}
}

func wireTools(defs []provider.ToolDef) []tool {
	var tools []tool
	for _, def := range defs {
		schema := def.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		tools = append(tools, tool{Name: def.Name, Description: def.Description, InputSchema: schema})
	}
	return tools
}

func (e *encoder) addMessage(msg provider.Message) {
	switch msg.Role {
	case "system":
		if strings.TrimSpace(msg.Content) != "" {
			b := block{Type: "text", Text: msg.Content}
			e.system = append(e.system, b)
			e.prompt = e.prompt.add("system", b)
		}
	case "assistant":
		if e.addCarried(msg) {
			return
		}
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
	e.prompt = e.prompt.add(role, b)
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
			if last != nil && last.raw == nil {
				previous = last
			}
			last = &e.messages[i].Content[j]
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
	ID          string            `json:"id"`
	Content     []json.RawMessage `json:"content"`
	StopReason  string            `json:"stop_reason"`
	StopDetails *struct {
		Category string `json:"category"`
	} `json:"stop_details"`
	Usage *usageWire `json:"usage"`
}

type usageWire struct {
	InputTokens   *int `json:"input_tokens"`
	OutputTokens  *int `json:"output_tokens"`
	OutputDetails *struct {
		ThinkingTokens *int `json:"thinking_tokens"`
	} `json:"output_tokens_details"`
	CacheReadTokens     *int `json:"cache_read_input_tokens"`
	CacheCreationTokens *int `json:"cache_creation_input_tokens"`
}

func readMessage(data []byte) (messagesResponse, error) {
	var wire messagesResponse
	if err := json.Unmarshal(data, &wire); err != nil {
		return wire, fmt.Errorf("decode anthropic response: %w", err)
	}
	return wire, nil
}

type replyBlock struct {
	Type     string          `json:"type"`
	Text     string          `json:"text"`
	Thinking string          `json:"thinking"`
	ID       string          `json:"id"`
	Name     string          `json:"name"`
	Input    json.RawMessage `json:"input"`
}

func (r messagesResponse) blocks() ([]replyBlock, error) {
	blocks := make([]replyBlock, len(r.Content))
	for i, raw := range r.Content {
		if err := json.Unmarshal(raw, &blocks[i]); err != nil {
			return nil, fmt.Errorf("decode anthropic response: %w", err)
		}
	}
	return blocks, nil
}

func (r messagesResponse) text() string {
	blocks, _ := r.blocks()
	var text strings.Builder
	for _, b := range blocks {
		text.WriteString(b.Text)
	}
	return text.String()
}

func decodeResponse(wire messagesResponse) (provider.Response, error) {
	out := provider.Response{ResponseID: wire.ID, Usage: normalizeUsage(wire.Usage)}
	blocks, err := wire.blocks()
	if err != nil {
		return out, err
	}
	var text, thinking strings.Builder
	var calls []provider.ToolCall
	for _, item := range blocks {
		switch item.Type {
		case "text":
			text.WriteString(item.Text)
		case "thinking":
			thinking.WriteString(item.Thinking)
		case "tool_use":
			calls = append(calls, provider.ToolCall{ID: item.ID, Name: item.Name, Arguments: toolInput(item.Input)})
		}
	}
	out.Text, out.Reasoning = text.String(), thinking.String()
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
	var thinking *int
	if u.OutputDetails != nil {
		thinking = u.OutputDetails.ThinkingTokens
	}
	return provider.Usage{
		InputTokens:      count(u.InputTokens) + cached + cacheWrite,
		OutputTokens:     count(u.OutputTokens),
		CachedTokens:     cached,
		CacheWriteTokens: cacheWrite,
		ReasoningTokens:  count(thinking),
		Present:          true,
		Complete:         u.InputTokens != nil && u.OutputTokens != nil,
		Fields: provider.UsageFields{
			InputTokens:      u.InputTokens != nil,
			OutputTokens:     u.OutputTokens != nil,
			CachedTokens:     u.CacheReadTokens != nil,
			CacheWriteTokens: u.CacheCreationTokens != nil,
			ReasoningTokens:  thinking != nil,
		},
	}
}

func count(n *int) int {
	if n == nil {
		return 0
	}
	return *n
}
