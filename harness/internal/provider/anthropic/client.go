// Package anthropic calls Claude models through the Messages API.
package anthropic

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	apiName          = "anthropic_messages"
	apiVersion       = "2026-10-21"
	defaultMaxTokens = 16000
	maxAttempts      = 3
	initialBackoff   = time.Second
	maxBodyBytes     = 64 << 20
	// idleTimeout limits the silence in a streamed reply, and wholeTimeout a reply that comes
	// in one piece.
	idleTimeout  = 2 * time.Minute
	wholeTimeout = 10 * time.Minute
)

// Client is a Messages API client.
type Client struct {
	BaseURL string
	APIKey  string
	// HTTPClient has the limit for the silence in a streamed reply as its timeout.
	HTTPClient *http.Client
	// WholeTimeout limits a reply that comes in one piece.
	WholeTimeout time.Duration
	Headers      map[string]string
	retryBackoff time.Duration
	// noStreams is set when the server can't stream.
	noStreams atomic.Bool
	mu        sync.Mutex
	// refused has the prompts whose thinking the server did not take back.
	refused map[string]bool
}

// NewClient returns a client for baseURL, such as https://api.anthropic.com.
func NewClient(baseURL, apiKey string) *Client {
	return &Client{
		BaseURL:      strings.TrimRight(baseURL, "/"),
		APIKey:       apiKey,
		HTTPClient:   &http.Client{Timeout: idleTimeout},
		WholeTimeout: wholeTimeout,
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
//
// It asks for a stream even when nobody reads along, because a server says nothing until a
// reply in one piece is complete.
func (c *Client) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if req.CallRecorder != nil {
		id := req.Call
		if id.RequestID == "" || id.Role == "" || id.CallID == "" {
			return provider.Response{}, errors.New("provider: call recorder requires request, role, and call identity")
		}
	}
	origin := provider.Origin{API: apiName, Endpoint: c.BaseURL, Model: req.ModelID}
	left := c.refusedPrompts()
	wire := encodeRequest(req, origin, left)
	wire.wire.Stream = !c.noStreams.Load()
	backoff := c.retryBackoff
	failures := 0
	for attempt := 1; ; attempt++ {
		res, err := c.attempt(ctx, req, wire, attempt)
		if err == nil {
			if !wire.wire.Stream {
				c.noStreams.Store(true)
			}
			c.refuse(left)
			if data := res.resp.Replay; len(data) > 0 {
				res.resp.Replay = provider.SealReplay(origin, data)
			}
			return res.resp, nil
		}
		switch {
		case refused(err) && len(wire.carried) > 0:
			for _, prompt := range wire.carried {
				left[prompt] = true
			}
			streams := wire.wire.Stream
			wire = encodeRequest(req, origin, left)
			wire.wire.Stream = streams
			continue
		case streamRefused(err) && wire.wire.Stream:
			wire.wire.Stream = false
			continue
		}
		if failures++; !res.retry || failures == maxAttempts {
			return res.resp, err
		}
		if err := wait(ctx, max(backoff, res.retryAfter)); err != nil {
			return res.resp, err
		}
		backoff *= 2
	}
}

// refused reports whether a server turned a request down for its content.
func refused(err error) bool {
	var apiErr *provider.APIError
	return errors.As(err, &apiErr) && apiErr.Kind == "" && apiErr.StatusCode == http.StatusBadRequest
}

// streamRefused reports whether a server says that it can't stream.
func streamRefused(err error) bool {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != "" {
		return false
	}
	return apiErr.StatusCode == http.StatusNotImplemented ||
		apiErr.StatusCode >= 400 && apiErr.StatusCode < 500 && strings.Contains(strings.ToLower(apiErr.Message), "stream")
}

func (c *Client) refusedPrompts() map[string]bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	refused := map[string]bool{}
	maps.Copy(refused, c.refused)
	return refused
}

// refuse keeps the thinking that follows those prompts out of later requests.
func (c *Client) refuse(prompts map[string]bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.refused == nil {
		c.refused = map[string]bool{}
	}
	maps.Copy(c.refused, prompts)
}

// Stream implements provider.Provider by delivering one completed response.
func (c *Client) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	resp, err := c.Complete(ctx, req)
	if err != nil {
		return nil, err
	}
	return &completedStream{resp: resp}, nil
}

func (c *Client) attempt(ctx context.Context, req provider.Request, wire encoded, n int) (attemptResult, error) {
	record := provider.CallRecord{
		CallIdentity: req.Call,
		Attempt:      n,
		API:          apiName,
		ModelID:      req.ModelID,
		Outcome:      provider.CallOutcomeSuccess,
		StartedAt:    time.Now().UTC(),
	}
	res, err := c.send(ctx, req, wire, &record)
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

func (c *Client) send(ctx context.Context, req provider.Request, wire encoded, record *provider.CallRecord) (attemptResult, error) {
	body, err := json.Marshal(wire.wire)
	if err != nil {
		return attemptResult{}, fmt.Errorf("encode anthropic request: %w", err)
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/v1/messages", bytes.NewReader(body))
	if err != nil {
		return attemptResult{}, err
	}
	httpReq.Header.Set("Content-Type", "application/json")
	c.authorize(httpReq)
	resp, err := c.do(httpReq, wire.wire.Stream)
	if err != nil {
		return attemptResult{retry: ctx.Err() == nil}, fmt.Errorf("anthropic messages: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	record.StatusCode = resp.StatusCode
	record.ProviderRequestID = resp.Header.Get("Request-Id")
	if wire.wire.Stream && resp.StatusCode < http.StatusBadRequest {
		live := provider.LiveReply{Show: req.OnDelta}
		reply, err := readStream(resp.Body, live.Delta)
		if err != nil {
			live.Fail()
			return attemptResult{resp: provider.Response{ResponseID: reply.ID, Usage: normalizeUsage(reply.Usage)}, retry: ctx.Err() == nil && retryable(err)}, err
		}
		out, err := wire.decode(reply)
		if err != nil {
			live.Fail()
		}
		return attemptResult{resp: out}, err
	}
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
	reply, err := readMessage(data)
	if err != nil {
		return attemptResult{}, err
	}
	out, err := wire.decode(reply)
	return attemptResult{resp: out}, err
}

// decode returns the reply to the request.
func (e encoded) decode(reply messagesResponse) (provider.Response, error) {
	out, err := decodeResponse(reply)
	if err == nil {
		out.Replay = carry(e.prompt, e.lead, reply.Content)
	}
	return out, err
}

// retryable reports whether a stream that broke may work when it is asked for again.
func retryable(err error) bool {
	var apiErr *provider.APIError
	return !errors.As(err, &apiErr) || apiErr.Kind == "" && provider.RetryableStatus(apiErr.StatusCode)
}

func (c *Client) do(req *http.Request, stream bool) (*http.Response, error) {
	if stream {
		req.Header.Set("Accept", "text/event-stream")
		return provider.DoStream(c.HTTPClient, req)
	}
	client := *c.HTTPClient
	if client.Timeout > 0 {
		client.Timeout = max(client.Timeout, c.WholeTimeout)
	}
	return client.Do(req)
}

func (c *Client) authorize(req *http.Request) {
	req.Header.Set("X-Api-Key", c.APIKey)
	req.Header.Set("Anthropic-Version", apiVersion)
	for name, value := range c.Headers {
		req.Header.Set(name, value)
	}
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
	return apiError(code, detail)
}

func apiError(code int, detail string) error {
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
