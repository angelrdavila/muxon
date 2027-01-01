// Package ollama calls local models through Ollama's own chat API. Its
// OpenAI-compatible API can't set the context window, and then drops the start
// of a long prompt without an error.
package ollama

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const (
	apiName      = "ollama_chat"
	maxBodyBytes = 8 << 20
	// requestTimeout allows for models that run partly on the CPU.
	requestTimeout = 30 * time.Minute
)

var errStreamCut = errors.New("ollama: the connection ended in the middle of a reply")

// Client is a client for one Ollama server.
type Client struct {
	BaseURL string
	// ContextWindow is the window Ollama loads the model with, in tokens.
	ContextWindow int
	HTTPClient    *http.Client
}

// NewClient returns a client for baseURL, such as http://localhost:11434.
func NewClient(baseURL string, contextWindow int) *Client {
	return &Client{
		BaseURL:       strings.TrimRight(baseURL, "/"),
		ContextWindow: contextWindow,
		HTTPClient:    &http.Client{Timeout: requestTimeout},
	}
}

// Complete implements provider.Provider.
func (c *Client) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	if req.CallRecorder != nil {
		id := req.Call
		if id.RequestID == "" || id.Role == "" || id.CallID == "" {
			return provider.Response{}, errors.New("provider: call recorder requires request, role, and call identity")
		}
	}
	record := provider.CallRecord{
		CallIdentity: req.Call, Attempt: 1, API: apiName, ModelID: req.ModelID,
		Outcome: provider.CallOutcomeSuccess, StartedAt: time.Now().UTC(),
	}
	origin := provider.Origin{API: apiName, Endpoint: c.BaseURL, Model: req.ModelID}
	var reply streamedReply
	live := provider.LiveReply{Show: req.OnDelta}
	status, err := c.stream(ctx, c.chatRequest(req, origin), func(piece chatResponse) { reply.add(piece, live.Delta) })
	resp := provider.Response{}
	if err == nil {
		resp = reply.whole().response()
		resp.Replay = provider.SealReplay(origin, carry(resp.Reasoning))
	} else {
		live.Fail()
	}
	record.StatusCode = status
	record.EndedAt = time.Now().UTC()
	record.FinishReason = resp.FinishReason
	record.Usage = resp.Usage
	if err != nil {
		record.Outcome = provider.CallOutcomeFailure
		record.Error = err.Error()
	}
	if req.CallRecorder != nil {
		if recordErr := req.CallRecorder.RecordCall(record); recordErr != nil {
			return resp, errors.Join(err, fmt.Errorf("record provider call: %w", recordErr))
		}
	}
	return resp, err
}

// Stream implements provider.Provider by delivering one completed response.
func (c *Client) Stream(ctx context.Context, req provider.Request) (provider.Stream, error) {
	resp, err := c.Complete(ctx, req)
	if err != nil {
		return nil, err
	}
	return &completedStream{resp: resp}, nil
}

// Load puts a model in memory with the client's context window, so the first
// call doesn't wait for it.
func (c *Client) Load(ctx context.Context, model string) error {
	_, err := c.post(ctx, "/api/chat", chatRequest{Model: model, Messages: []chatMessage{}, Options: options{NumCtx: c.ContextWindow}}, nil)
	return err
}

// Model is one installed model.
type Model struct {
	Name          string
	ContextWindow int
	// Tools reports whether the model's template supports tool calls.
	Tools bool
	// Vision reports whether the model sees pictures.
	Vision bool
}

// ListModels returns the installed models that can chat.
func (c *Client) ListModels(ctx context.Context) ([]Model, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/api/tags", nil)
	if err != nil {
		return nil, err
	}
	var wire struct {
		Models []struct {
			Name    string `json:"name"`
			Details struct {
				ContextLength int `json:"context_length"`
			} `json:"details"`
			Capabilities []string `json:"capabilities"`
		} `json:"models"`
	}
	if _, err := c.send(req, &wire); err != nil {
		return nil, err
	}
	var models []Model
	for _, m := range wire.Models {
		model := Model{Name: m.Name, ContextWindow: m.Details.ContextLength}
		chat := len(m.Capabilities) == 0
		for _, capability := range m.Capabilities {
			chat = chat || capability == "completion"
			model.Tools = model.Tools || capability == "tools"
			model.Vision = model.Vision || capability == "vision"
		}
		if chat {
			models = append(models, model)
		}
	}
	return models, nil
}

// SeesPictures implements [provider.VisionReporter].
func (c *Client) SeesPictures(ctx context.Context, model string) (bool, error) {
	models, err := c.ListModels(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(models, func(m Model) bool { return m.Name == model && m.Vision }), nil
}

func (c *Client) post(ctx context.Context, path string, body, out any) (int, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, fmt.Errorf("encode ollama request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+path, bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	return c.send(req, out)
}

// stream posts a chat request and passes on the pieces of the reply.
func (c *Client) stream(ctx context.Context, body chatRequest, onPiece func(chatResponse)) (int, error) {
	data, err := json.Marshal(body)
	if err != nil {
		return 0, fmt.Errorf("encode ollama request: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/api/chat", bytes.NewReader(data))
	if err != nil {
		return 0, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := provider.DoStream(c.HTTPClient, req)
	if err != nil {
		return 0, failed(ctx, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode >= http.StatusBadRequest {
		data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
		if err != nil {
			return resp.StatusCode, fmt.Errorf("ollama: %w", err)
		}
		return resp.StatusCode, httpError(resp.StatusCode, data)
	}
	pieces := json.NewDecoder(resp.Body)
	for {
		var piece struct {
			chatResponse
			Done  *bool  `json:"done"`
			Error string `json:"error"`
		}
		err := pieces.Decode(&piece)
		switch {
		case errors.Is(err, io.EOF):
			return resp.StatusCode, errStreamCut
		case err != nil && ctx.Err() != nil:
			return resp.StatusCode, ctx.Err()
		case err != nil:
			return resp.StatusCode, fmt.Errorf("decode ollama response: %w", err)
		case piece.Error != "":
			return resp.StatusCode, textError(http.StatusInternalServerError, piece.Error)
		}
		onPiece(piece.chatResponse)
		if piece.Done == nil || *piece.Done {
			return resp.StatusCode, nil
		}
	}
}

func failed(ctx context.Context, err error) error {
	if ctxErr := ctx.Err(); ctxErr != nil {
		return ctxErr
	}
	return &provider.APIError{Message: fmt.Sprintf("ollama: %v", err)}
}

func (c *Client) send(req *http.Request, out any) (int, error) {
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return 0, failed(req.Context(), err)
	}
	defer func() { _ = resp.Body.Close() }()
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBodyBytes))
	if err != nil {
		return resp.StatusCode, fmt.Errorf("ollama: %w", err)
	}
	if resp.StatusCode >= http.StatusBadRequest {
		return resp.StatusCode, httpError(resp.StatusCode, data)
	}
	if out == nil {
		return resp.StatusCode, nil
	}
	if err := json.Unmarshal(data, out); err != nil {
		return resp.StatusCode, fmt.Errorf("decode ollama response: %w", err)
	}
	return resp.StatusCode, nil
}

func httpError(code int, data []byte) error {
	var wire struct {
		Error string `json:"error"`
	}
	detail := strings.TrimSpace(string(data))
	if json.Unmarshal(data, &wire) == nil && wire.Error != "" {
		detail = wire.Error
	}
	return textError(code, detail)
}

func textError(code int, detail string) error {
	kind := provider.APIErrorKind("")
	switch {
	case provider.IsContextLength(code, detail):
		kind = provider.APIErrorContextLength
	case strings.Contains(detail, "does not support tools"):
		kind = provider.APIErrorToolsRejected
	}
	return &provider.APIError{Kind: kind, StatusCode: code, Message: fmt.Sprintf("ollama: %d: %s", code, detail)}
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
