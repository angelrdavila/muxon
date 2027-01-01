package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"path"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// speaksResponses reports whether a model uses the Responses API.
func (c *Client) speaksResponses(model string) bool {
	return slices.ContainsFunc(c.ResponsesModels, func(pattern string) bool {
		matched, err := path.Match(pattern, model)
		return pattern == AllModels || pattern == model || err == nil && matched
	})
}

func (c *Client) responsesEndpoint() string {
	if c.ResponsesURL != "" {
		return c.ResponsesURL
	}
	return strings.TrimRight(c.BaseURL, "/") + "/responses"
}

type responsesTool struct {
	Type        string          `json:"type"`
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type responsesHTTP struct {
	Model           string          `json:"model"`
	Instructions    string          `json:"instructions,omitempty"`
	Input           []any           `json:"input"`
	Tools           []responsesTool `json:"tools,omitempty"`
	MaxOutputTokens int             `json:"max_output_tokens,omitempty"`
	Store           bool            `json:"store"`
	Stream          bool            `json:"stream,omitempty"`
	Include         []string        `json:"include,omitempty"`
}

func (c *Client) completeResponses(ctx context.Context, req provider.Request, calls *callSession) (provider.Response, error) {
	body, err := c.encodeResponses(req)
	if err != nil {
		return provider.Response{}, err
	}
	var out provider.Response
	err = withRetry(ctx, c.retryBackoff, func() error {
		httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.responsesEndpoint(), bytes.NewReader(body))
		if err != nil {
			return err
		}
		c.authorize(httpReq)
		send := c.HTTPClient.Do
		if c.StreamOnly {
			httpReq.Header.Set("Accept", "text/event-stream")
			send = c.doStream
		}
		attempt := calls.start()
		out = provider.Response{}
		resp, err := send(httpReq)
		if resp != nil {
			attempt.record.StatusCode = resp.StatusCode
			attempt.record.ProviderRequestID = providerRequestID(resp.Header)
		}
		if err != nil {
			return attempt.end(out, fmt.Errorf("responses: %w", err))
		}
		defer resp.Body.Close()
		if c.StreamOnly && resp.StatusCode < 400 {
			live := liveAttempt{show: req.OnDelta}
			if out, err = readResponsesStream(resp.Body, live.delta); err != nil {
				live.fail()
			}
			return attempt.end(out, err)
		}
		b, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		if err != nil {
			return attempt.end(out, fmt.Errorf("responses: %w", err))
		}
		if resp.StatusCode >= 400 {
			var wire responsesBody
			if json.Unmarshal(b, &wire) == nil {
				out = responseMetadata(wire)
			}
			return attempt.end(out, classifyHTTPError(resp, string(b)))
		}
		decoded, decodeErr := decodeResponses(b)
		out = decoded
		return attempt.end(out, decodeErr)
	})
	return out, err
}

func (c *Client) encodeResponses(req provider.Request) ([]byte, error) {
	var instructions []string
	var input []any
	for _, msg := range req.Messages {
		switch msg.Role {
		case "system":
			if text := strings.TrimSpace(msg.Content); text != "" {
				instructions = append(instructions, text)
			}
		case "assistant":
			if len(msg.Replay) > 0 {
				var items []any
				if err := json.Unmarshal(msg.Replay, &items); err != nil {
					return nil, fmt.Errorf("responses replay: %w", err)
				}
				if c.StreamOnly {
					items = slices.DeleteFunc(items, lostReasoning)
				}
				input = append(input, items...)
				continue
			}
			if msg.Content != "" {
				input = append(input, map[string]string{"role": "assistant", "content": msg.Content})
			}
			for _, call := range msg.ToolCalls {
				args := string(call.Arguments)
				if args == "" {
					args = "{}"
				}
				input = append(input, map[string]string{
					"type":      "function_call",
					"call_id":   call.ID,
					"name":      call.Name,
					"arguments": args,
				})
			}
		case "tool":
			input = append(input, map[string]any{
				"type":    "function_call_output",
				"call_id": msg.ToolCallID,
				"output":  responsesContent(msg),
			})
		default:
			input = append(input, map[string]any{"role": "user", "content": responsesContent(msg)})
		}
	}
	if len(input) == 0 {
		input = append(input, map[string]string{"role": "user", "content": ""})
	}
	var tools []responsesTool
	for _, tool := range req.Tools {
		params := tool.Parameters
		if len(params) == 0 {
			params = json.RawMessage(`{"type":"object","properties":{}}`)
		}
		tools = append(tools, responsesTool{
			Type:        "function",
			Name:        tool.Name,
			Description: tool.Description,
			Parameters:  params,
		})
	}
	wire := responsesHTTP{
		Model:           req.ModelID,
		Instructions:    strings.Join(instructions, "\n\n"),
		Input:           input,
		Tools:           tools,
		MaxOutputTokens: req.MaxOutputTokens,
		Store:           false,
	}
	if c.StreamOnly {
		wire.Stream, wire.Include = true, []string{encryptedReasoning}
	}
	if c.NoOutputLimit {
		wire.MaxOutputTokens = 0
	}
	return json.Marshal(wire)
}

func responsesContent(msg provider.Message) any {
	images := msg.Sendable()
	if len(images) == 0 {
		return msg.Content
	}
	var parts []map[string]string
	if msg.Content != "" {
		parts = append(parts, map[string]string{"type": "input_text", "text": msg.Content})
	}
	for _, image := range images {
		parts = append(parts, map[string]string{"type": "input_image", "image_url": image.DataURL()})
	}
	return parts
}

type responsesUsageWire struct {
	InputTokens  *int `json:"input_tokens"`
	OutputTokens *int `json:"output_tokens"`
	InputDetails *struct {
		CachedTokens *int `json:"cached_tokens"`
	} `json:"input_tokens_details"`
	OutputDetails *struct {
		ReasoningTokens *int `json:"reasoning_tokens"`
	} `json:"output_tokens_details"`
	Cost          *float64 `json:"cost"`
	EstimatedCost *float64 `json:"estimated_cost"`
}

type responsesBody struct {
	ID                string            `json:"id"`
	Output            []json.RawMessage `json:"output"`
	Error             *responsesError   `json:"error"`
	IncompleteDetails *struct {
		Reason string `json:"reason"`
	} `json:"incomplete_details"`
	Usage *responsesUsageWire `json:"usage"`
}

func responseMetadata(wire responsesBody) provider.Response {
	return provider.Response{
		ResponseID: wire.ID,
		Usage:      normalizeResponsesUsage(wire.Usage),
	}
}

func normalizeResponsesUsage(u *responsesUsageWire) provider.Usage {
	if u == nil {
		return provider.Usage{}
	}
	var cached, reasoning *int
	if u.InputDetails != nil {
		cached = u.InputDetails.CachedTokens
	}
	if u.OutputDetails != nil {
		reasoning = u.OutputDetails.ReasoningTokens
	}
	cost := u.Cost
	if cost == nil {
		cost = u.EstimatedCost
	}
	return buildUsage(u.InputTokens, u.OutputTokens, cached, nil, reasoning, cost)
}

func decodeResponses(body []byte) (provider.Response, error) {
	var wire responsesBody
	if err := json.Unmarshal(body, &wire); err != nil {
		return responseMetadata(wire), fmt.Errorf("responses: %w", err)
	}
	return readResponses(wire)
}

func readResponses(wire responsesBody) (provider.Response, error) {
	out := responseMetadata(wire)
	if wire.Error != nil && (wire.Error.Message != "" || wire.Error.Code != "") {
		return out, wire.Error.asError()
	}
	var text []string
	for _, raw := range wire.Output {
		var item struct {
			Type      string          `json:"type"`
			CallID    string          `json:"call_id"`
			ID        string          `json:"id"`
			Name      string          `json:"name"`
			Arguments string          `json:"arguments"`
			Content   json.RawMessage `json:"content"`
		}
		if err := json.Unmarshal(raw, &item); err != nil {
			return out, fmt.Errorf("responses output: %w", err)
		}
		switch item.Type {
		case "message", "":
			if line := outputText(item.Content); line != "" {
				text = append(text, line)
			}
		case "function_call":
			id := item.CallID
			if id == "" {
				id = item.ID
			}
			args := item.Arguments
			if args == "" {
				args = "{}"
			}
			out.ToolCalls = append(out.ToolCalls, provider.ToolCall{
				ID:        id,
				Name:      item.Name,
				Arguments: json.RawMessage(args),
			})
		}
	}
	out.Text = strings.Join(text, "")
	if len(out.ToolCalls) > 0 {
		out.FinishReason = "tool_calls"
	} else if out.Text != "" {
		out.FinishReason = "stop"
	}
	if wire.IncompleteDetails != nil && wire.IncompleteDetails.Reason == "max_output_tokens" {
		out.FinishReason = "length"
	}
	if len(wire.Output) > 0 {
		out.Replay = json.RawMessage(appendJSONArray(wire.Output))
	}
	return out, nil
}

func outputText(content json.RawMessage) string {
	if len(content) == 0 || string(content) == "null" {
		return ""
	}
	var plain string
	if err := json.Unmarshal(content, &plain); err == nil {
		return plain
	}
	var parts []struct {
		Type string `json:"type"`
		Text string `json:"text"`
	}
	if err := json.Unmarshal(content, &parts); err != nil {
		return ""
	}
	var b strings.Builder
	for _, part := range parts {
		if part.Type == "" || part.Type == "output_text" || part.Type == "text" {
			b.WriteString(part.Text)
		}
	}
	return b.String()
}

func appendJSONArray(items []json.RawMessage) []byte {
	var b bytes.Buffer
	b.WriteByte('[')
	for i, item := range items {
		if i > 0 {
			b.WriteByte(',')
		}
		b.Write(item)
	}
	b.WriteByte(']')
	return b.Bytes()
}

type singleResponse struct {
	resp provider.Response
	done bool
}

func (s *singleResponse) Next() (provider.Response, error) {
	if s.done {
		return provider.Response{}, fmt.Errorf("stream closed")
	}
	s.done = true
	return s.resp, nil
}

func (s *singleResponse) Close() error {
	s.done = true
	return nil
}
