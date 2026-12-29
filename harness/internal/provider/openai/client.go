package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

// servedModelHeader is how a muxon-server names the model that it chose.
const servedModelHeader = "X-Muxon-Model"

// AllModels in Client.ResponsesModels stands for every model.
const AllModels = "*"

// Client is an OpenAI-compatible client. It uses the chat completions API, and
// the Responses API for the models in ResponsesModels.
type Client struct {
	BaseURL    string
	APIKey     string
	HTTPClient *http.Client
	Headers    map[string]string
	// ResponsesModels are model names or path.Match patterns.
	ResponsesModels []string
	// ResponsesURL replaces BaseURL + "/responses".
	ResponsesURL string
	retryBackoff time.Duration
	limits       outputLimits
}

// NewClient returns a client with sane defaults.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		APIKey:       apiKey,
		retryBackoff: initialBackoff,
		HTTPClient: &http.Client{
			Timeout: 120 * time.Second,
		},
	}
}

type chatRequest struct {
	Model          string              `json:"model"`
	Messages       []chatMessage       `json:"messages"`
	Stream         bool                `json:"stream"`
	StreamOptions  *streamOptionsWire  `json:"stream_options,omitempty"`
	Tools          []toolWire          `json:"tools,omitempty"`
	ResponseFormat *responseFormatWire `json:"response_format,omitempty"`
	// Servers know one of these names for the output limit. See [outputLimits].
	MaxTokens           int `json:"max_tokens,omitempty"`
	MaxCompletionTokens int `json:"max_completion_tokens,omitempty"`
}

type streamOptionsWire struct {
	IncludeUsage bool `json:"include_usage"`
}

type responseFormatWire struct {
	Type       string          `json:"type"`
	JSONSchema *jsonSchemaWire `json:"json_schema,omitempty"`
}

type jsonSchemaWire struct {
	Name   string          `json:"name"`
	Schema json.RawMessage `json:"schema"`
}

type chatMessage struct {
	Role       string         `json:"role"`
	Content    string         `json:"content,omitempty"`
	ToolCalls  []toolCallWire `json:"tool_calls,omitempty"`
	ToolCallID string         `json:"tool_call_id,omitempty"`
	Name       string         `json:"name,omitempty"`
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

type toolCallWire struct {
	ID       string     `json:"id"`
	Type     string     `json:"type"`
	Function toolCallFn `json:"function"`
}

type toolCallFn struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

type chatResponse struct {
	ID      string `json:"id"`
	Choices []struct {
		Message struct {
			Content          string         `json:"content"`
			ReasoningContent string         `json:"reasoning_content"`
			Reasoning        string         `json:"reasoning"`
			ToolCalls        []toolCallWire `json:"tool_calls"`
		} `json:"message"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usageWire `json:"usage"`
}

type usageWire struct {
	PromptTokens     *int     `json:"prompt_tokens"`
	CompletionTokens *int     `json:"completion_tokens"`
	Cost             *float64 `json:"cost"`
	EstimatedCost    *float64 `json:"estimated_cost"`
	PromptDetails    *struct {
		CachedTokens     *int `json:"cached_tokens"`
		CacheWriteTokens *int `json:"cache_write_tokens"`
	} `json:"prompt_tokens_details"`
	CompletionDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"completion_tokens_details"`
}

// Complete implements provider.Provider.
func (c *Client) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	api := "openai_chat"
	if c.speaksResponses(req.ModelID) {
		api = "openai_responses"
	}
	calls, err := newCallSession(req, api)
	if err != nil {
		return provider.Response{}, err
	}
	if c.speaksResponses(req.ModelID) {
		return c.completeResponses(ctx, req, calls)
	}
	out, err := c.completeOnce(ctx, req, calls)
	if err != nil {
		if apiErr, ok := err.(*provider.APIError); ok && apiErr.Kind == provider.APIErrorConstraintRejected {
			if req.ResponseFormat.Kind == provider.FormatJSONSchema {
				req.ResponseFormat = provider.ResponseFormat{Kind: provider.FormatJSONObject}
				return c.completeOnce(ctx, req, calls)
			}
		}
	}
	return out, err
}

func (c *Client) completeOnce(ctx context.Context, req provider.Request, calls *callSession) (provider.Response, error) {
	return c.withOutputLimit(req, func(field limitField) (provider.Response, error) {
		return c.sendChat(ctx, req, field, calls)
	})
}

func (c *Client) sendChat(ctx context.Context, req provider.Request, field limitField, calls *callSession) (provider.Response, error) {
	body, err := c.encodeRequest(req, field, false)
	if err != nil {
		return provider.Response{}, err
	}
	var out provider.Response
	err = withRetry(ctx, c.retryBackoff, func() error {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
		if err != nil {
			return err
		}
		c.authorize(httpReq)
		attempt := calls.start()
		out = provider.Response{}
		resp, err := c.HTTPClient.Do(httpReq)
		if resp != nil {
			attempt.record.StatusCode = resp.StatusCode
			attempt.record.ProviderRequestID = providerRequestID(resp.Header)
			attempt.record.ServedModel = resp.Header.Get(servedModelHeader)
		}
		if err != nil {
			return attempt.end(out, err)
		}
		defer resp.Body.Close()
		if resp.StatusCode >= 400 {
			b, _ := io.ReadAll(resp.Body)
			var cr chatResponse
			if json.Unmarshal(b, &cr) == nil {
				out = decodeResponse(cr)
			}
			return attempt.end(out, classifyHTTPError(resp, string(b)))
		}
		var cr chatResponse
		decodeErr := json.NewDecoder(resp.Body).Decode(&cr)
		out = decodeResponse(cr)
		return attempt.end(out, decodeErr)
	})
	return out, err
}

// Stream implements provider.Provider.
func (c *Client) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	api := "openai_chat"
	if c.speaksResponses(req.ModelID) {
		api = "openai_responses"
	}
	calls, err := newCallSession(req, api)
	if err != nil {
		return nil, err
	}
	if c.speaksResponses(req.ModelID) {
		resp, err := c.completeResponses(ctx, req, calls)
		if err != nil {
			return nil, err
		}
		return &singleResponse{resp: resp}, nil
	}
	body, err := c.encodeRequest(req, c.limits.field(req.ModelID), true)
	if err != nil {
		return nil, err
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	c.authorize(httpReq)
	httpReq.Header.Set("Accept", "text/event-stream")
	attempt := calls.start()
	resp, err := c.HTTPClient.Do(httpReq)
	if resp != nil {
		attempt.record.StatusCode = resp.StatusCode
		attempt.record.ProviderRequestID = providerRequestID(resp.Header)
		attempt.record.ServedModel = resp.Header.Get(servedModelHeader)
	}
	if err != nil {
		return nil, attempt.end(provider.Response{}, err)
	}
	if resp.StatusCode >= 400 {
		b, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		var cr chatResponse
		out := provider.Response{}
		if json.Unmarshal(b, &cr) == nil {
			out = decodeResponse(cr)
		}
		var streamErr error = fmt.Errorf("openai chat stream: %s: %s", resp.Status, string(b))
		if message, ok := serverRefusal(resp.StatusCode, string(b)); ok {
			streamErr = &provider.APIError{Kind: provider.APIErrorRefused, StatusCode: resp.StatusCode, Message: message}
		}
		return nil, attempt.end(out, streamErr)
	}
	return newSSEStream(resp.Body, attempt), nil
}

func (c *Client) authorize(req *http.Request) {
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+c.APIKey)
	for k, v := range c.Headers {
		if v != "" {
			req.Header.Set(k, v)
		}
	}
}

func (c *Client) encodeRequest(req provider.Request, field limitField, stream bool) ([]byte, error) {
	msgs := make([]chatMessage, 0, len(req.Messages))
	for _, m := range req.Messages {
		cm := chatMessage{Role: m.Role, Content: m.Content, ToolCallID: m.ToolCallID, Name: m.Name}
		for _, tc := range m.ToolCalls {
			cm.ToolCalls = append(cm.ToolCalls, toolCallWire{
				ID:   tc.ID,
				Type: "function",
				Function: toolCallFn{
					Name:      tc.Name,
					Arguments: string(tc.Arguments),
				},
			})
		}
		msgs = append(msgs, cm)
	}
	tools := make([]toolWire, 0, len(req.Tools))
	for _, td := range req.Tools {
		tools = append(tools, toolWire{
			Type: "function",
			Function: toolFnWire{
				Name:        td.Name,
				Description: td.Description,
				Parameters:  td.Parameters,
			},
		})
	}
	wire := chatRequest{
		Model:    req.ModelID,
		Messages: msgs,
		Stream:   stream,
		Tools:    tools,
	}
	switch field {
	case limitMaxTokens:
		wire.MaxTokens = req.MaxOutputTokens
	case limitMaxCompletionTokens:
		wire.MaxCompletionTokens = req.MaxOutputTokens
	}
	if stream {
		wire.StreamOptions = &streamOptionsWire{IncludeUsage: true}
	}
	if req.ResponseFormat.Kind == provider.FormatJSONObject {
		wire.ResponseFormat = &responseFormatWire{Type: "json_object"}
	}
	if req.ResponseFormat.Kind == provider.FormatJSONSchema && req.ResponseFormat.Schema != nil {
		sb, _ := json.Marshal(req.ResponseFormat.Schema)
		wire.ResponseFormat = &responseFormatWire{
			Type: "json_schema",
			JSONSchema: &jsonSchemaWire{
				Name:   req.ResponseFormat.Name,
				Schema: sb,
			},
		}
	}
	return json.Marshal(wire)
}

func classifyHTTPError(resp *http.Response, body string) error {
	code := resp.StatusCode
	if message, ok := serverRefusal(code, body); ok {
		return &provider.APIError{Kind: provider.APIErrorRefused, StatusCode: code, Message: message}
	}
	low := strings.ToLower(body)
	if code == 400 && (strings.Contains(low, "response_format") || strings.Contains(low, "json_schema")) {
		return &provider.APIError{Kind: provider.APIErrorConstraintRejected, StatusCode: code, Message: body}
	}
	out := &provider.APIError{
		StatusCode: code,
		Message:    fmt.Sprintf("openai chat: %d: %s", code, body),
		RetryAfter: provider.RetryAfter(resp.Header, time.Now()),
	}
	if provider.IsContextLength(code, body) {
		out.Kind = provider.APIErrorContextLength
	}
	return out
}

// serverRefusal returns the message of a muxon-server that refuses a request
// for a reason that a retry can't change, such as a used-up limit.
func serverRefusal(code int, body string) (string, bool) {
	var reply struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if code >= 500 || json.Unmarshal([]byte(body), &reply) != nil || reply.Error.Type != "muxon_server_error" {
		return "", false
	}
	return reply.Error.Message, true
}

func decodeResponse(cr chatResponse) provider.Response {
	var out provider.Response
	out.ResponseID = cr.ID
	if len(cr.Choices) > 0 {
		ch := cr.Choices[0]
		out.Text = ch.Message.Content
		out.Reasoning = ch.Message.ReasoningContent
		if out.Reasoning == "" {
			out.Reasoning = ch.Message.Reasoning
		}
		out.FinishReason = ch.FinishReason
		for _, tc := range ch.Message.ToolCalls {
			out.ToolCalls = append(out.ToolCalls, provider.ToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: json.RawMessage(tc.Function.Arguments),
			})
		}
	}
	out.Usage = normalizeUsage(cr.Usage)
	return out
}

func normalizeUsage(u *usageWire) provider.Usage {
	if u == nil {
		return provider.Usage{}
	}
	var cached, cacheWrite, reasoning *int
	if u.PromptDetails != nil {
		cached = u.PromptDetails.CachedTokens
		cacheWrite = u.PromptDetails.CacheWriteTokens
	}
	if u.CompletionDetails != nil {
		reasoning = u.CompletionDetails.ReasoningTokens
	}
	cost := u.Cost
	if cost == nil {
		cost = u.EstimatedCost
	}
	return buildUsage(u.PromptTokens, u.CompletionTokens, cached, cacheWrite, reasoning, cost)
}

func buildUsage(input, output, cached, cacheWrite, reasoning *int, cost *float64) provider.Usage {
	out := provider.Usage{
		Present:  true,
		Complete: input != nil && output != nil,
		Fields: provider.UsageFields{
			InputTokens:      input != nil,
			OutputTokens:     output != nil,
			CachedTokens:     cached != nil,
			CacheWriteTokens: cacheWrite != nil,
			ReasoningTokens:  reasoning != nil,
			ProviderCostUSD:  cost != nil,
		},
	}
	if input != nil {
		out.InputTokens = *input
	}
	if output != nil {
		out.OutputTokens = *output
	}
	if cached != nil {
		out.CachedTokens = *cached
	}
	if cacheWrite != nil {
		out.CacheWriteTokens = *cacheWrite
	}
	if reasoning != nil {
		out.ReasoningTokens = *reasoning
	}
	if cost != nil {
		out.ProviderCostUSD = *cost
	}
	return out
}
