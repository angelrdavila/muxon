package openai

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"strings"
)

const (
	pingPrompt = "Reply with OK."
	pingTokens = 16
)

// Ping sends a one-message request to confirm the key and model work.
func (c *Client) Ping(ctx context.Context, model string) error {
	if c.speaksResponses(model) {
		_, err := c.Complete(ctx, provider.Request{ModelID: model, Messages: []provider.Message{{Role: "user", Content: pingPrompt}}})
		return err
	}
	status, err := c.pingChat(ctx, model, pingTokens)
	if status == http.StatusBadRequest {
		// Some models refuse max_tokens, or a limit this low.
		_, err = c.pingChat(ctx, model, 0)
	}
	return err
}

// pingChat returns the HTTP status, or 0 without a response. A maxTokens of 0
// sends no limit.
func (c *Client) pingChat(ctx context.Context, model string, maxTokens int) (int, error) {
	request := map[string]any{
		"model":    model,
		"messages": []map[string]string{{"role": "user", "content": pingPrompt}},
		"stream":   false,
	}
	if maxTokens > 0 {
		request["max_tokens"] = maxTokens
	}
	body, err := json.Marshal(request)
	if err != nil {
		return 0, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return 0, err
	}
	c.authorize(req)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return 0, fmt.Errorf("reach %s: %w", c.BaseURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 400 {
		_, _ = io.Copy(io.Discard, resp.Body)
		return resp.StatusCode, nil
	}
	b, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	return resp.StatusCode, fmt.Errorf("%s: %s", resp.Status, errorMessage(b))
}

func errorMessage(body []byte) string {
	var wire struct {
		Error any `json:"error"`
	}
	if err := json.Unmarshal(body, &wire); err == nil && wire.Error != nil {
		switch e := wire.Error.(type) {
		case string:
			return e
		case map[string]any:
			if msg, ok := e["message"].(string); ok && msg != "" {
				return msg
			}
		}
	}
	msg := strings.TrimSpace(string(body))
	if len(msg) > 200 {
		msg = msg[:200] + "…"
	}
	if msg == "" {
		return "no response body"
	}
	return msg
}
