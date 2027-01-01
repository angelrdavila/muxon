// Package anthropic calls Claude models through the Messages API.
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	apiName          = "anthropic_messages"
	apiVersion       = "2026-10-21"
	defaultMaxTokens = 16000
	maxAttempts      = 3
	initialBackoff   = time.Second
	maxBodyBytes     = 8 << 20
	requestTimeout   = 10 * time.Minute
)

// Client is a Messages API client.
type Client struct {
	BaseURL      string
	APIKey       string
	HTTPClient   *http.Client
	retryBackoff time.Duration
}

// NewClient returns a client for baseURL, such as https://api.anthropic.com.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		APIKey:       apiKey,
		HTTPClient:   &http.Client{Timeout: requestTimeout},
		retryBackoff: initialBackoff,
	}
}

type attemptResult struct {
	resp       provider.Response
	retry      bool
	retryAfter time.Duration
}

// Complete implements provider.Provider. It ignores req.ResponseFormat, so
// callers must parse and validate structured text themselves. A refusal is an
// error rather than a switch to another model, which keeps eval results
// attributable to the model that was asked for.
func (c *Client) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if req.CallRecorder != nil {
		id := req.Call
		if id.RequestID == "" || id.Role == "" || id.CallID == "" {
			return provider.Response{}, errors.New("provider: call recorder requires request, role, and call identity")
		}
	}
	body, err := encodeRequest(req)
	if err != nil {
		return provider.Response{}, fmt.Errorf("encode anthropic request: %w", err)
	}
	backoff := c.retryBackoff
	for attempt := 1; ; attempt++ {
		res, err := c.attempt(ctx, req, body, attempt)
		if err == nil || !res.retry || attempt == maxAttempts {
			return res.resp, err
		}
		if err := wait(ctx, max(backoff, res.retryAfter)); err != nil {
			return res.resp, err
		}
		backoff *= 2
	}
}

// Stream implements provider.Provider by delivering one completed response.
func (c *Client) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	resp, err := c.Complete(ctx, req)
	if err != nil {
		return nil, err
	}
	return &completedStream{resp: resp}, nil
}

func (c *Client) attempt(ctx context.Context, req provider.Request, body []byte, n int) (attemptResult, error) {
	record := provider.CallRecord{
		CallIdentity: req.Call,
		Attempt:      n,
		API:          apiName,
		ModelID:      req.ModelID,
		Outcome:      provider.CallOutcomeSuccess,
		StartedAt:    time.Now().UTC(),
	}
	res, err := c.send(ctx, body, &record)
	record.EndedAt = time.Now().UTC()
	record.ProviderResponseID = res.resp.ResponseID
	record.FinishReason = res.resp.FinishReason
	record.Usage = res.resp.Usage
	if err != nil {
		record.Outcome = provider.CallOutcomeFailure
		record.Error = err.Error()
	}
	if req.CallRecorder == nil {
		return res, err
	}
	if recordErr := req.CallRecorder.RecordCall(record); recordErr != nil {
		res.retry = false
		return res, errors.Join(err, fmt.Errorf("record provider call: %w", recordErr))
	}
	return res, err
}

func (c *Client) send(ctx context.Context, body []byte, record *provider.CallRecord) (attemptResult, error) {
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return attemptResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	c.authorize(httpReq)
	resp, err := c.HTTPClient.Do(httpReq)
	if err != nil {
		return attemptResult{retry: ctx.Err() == nil}, fmt.Errorf("anthropic messages: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	record.StatusCode = resp.StatusCode
	record.ProviderRequestID = resp.Header.Get("Request-Id")
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return attemptResult{retry: ctx.Err() == nil}, fmt.Errorf("anthropic messages: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return attemptResult{
			retry:      provider.RetryableStatus(resp.StatusCode),
			retryAfter: provider.RetryAfter(resp.Header, time.Now()),
		}, httpError(resp.StatusCode, data)
	}
	out, err := decodeResponse(data)
	return attemptResult{resp: out}, err
}

func (c *Client) authorize(req *http.Request) {
	req.Header.Set("X-Api-Key", c.APIKey)
	req.Header.Set("Anthropic-Version", apiVersion)
}

type modelInfo struct {
	MaxInputTokens int `json:"max_input_tokens"`
	Capabilities   struct {
		ImageInput struct {
			Supported bool `json:"supported"`
		} `json:"image_input"`
	} `json:"capabilities"`
}

// SeesPictures implements [provider.VisionReporter].
func (c *Client) SeesPictures(ctx context.Context, model string) (bool, error) {
	info, err := c.model(ctx, model)
	return info.Capabilities.ImageInput.Supported, err
}

// ContextWindow implements [provider.WindowReporter].
func (c *Client) ContextWindow(ctx context.Context, model string) (provider.Window, error) {
	info, err := c.model(ctx, model)
	return provider.Window{Usable: max(0, info.MaxInputTokens)}, err
}

// model asks the server what it says about a model.
func (c *Client) model(ctx context.Context, model string) (modelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/v1/models/"+url.PathEscape(model), nil)
	if err != nil {
		return modelInfo{}, err
	}
	c.authorize(req)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return modelInfo{}, fmt.Errorf("anthropic models: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return modelInfo{}, fmt.Errorf("anthropic models: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return modelInfo{}, httpError(resp.StatusCode, data)
	}
	var info modelInfo
	if err := json.Unmarshal(data, &info); err != nil {
		return modelInfo{}, fmt.Errorf("decode anthropic model: %w", err)
	}
	return info, nil
}

func httpError(code int, data []byte) error {
	var wire struct {
		Error struct {
			Type    string `json:"type"`
			Message string `json:"message"`
		} `json:"error"`
	}
	detail := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &wire) == nil && wire.Error.Type != "" {
		detail = wire.Error.Type + ": " + wire.Error.Message
	}
	kind := provider.APIErrorKind("")
	if provider.IsContextLength(code, detail) {
		kind = provider.APIErrorContextLength
	}
	return &provider.APIError{
		Kind:       kind,
		StatusCode: code,
		Message:    fmt.Sprintf("anthropic messages: %d: %s", code, detail),
	}
}

func wait(ctx context.Context, d time.Duration) error {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}

type completedStream struct {
	resp provider.Response
	done bool
}

func (s *completedStream) Next() (provider.Response, error) {
	if s.done {
		return provider.Response{}, errors.New("stream closed")
	}
	s.done = true
	return s.resp, nil
}

func (s *completedStream) Close() error {
	s.done = true
	return nil
}
