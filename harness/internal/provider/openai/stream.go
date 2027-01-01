package openai

import (
	"bufio"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

var (
	errStreamClosedEarly = errors.New("openai chat stream closed before terminal chunk")
	errStreamCut         = errors.New("openai chat: the connection ended in the middle of a reply")
)

// maxStreamFailures is how many calls in a row may fail to stream and then work
// without it, before muxon stops asking that model to stream.
const maxStreamFailures = 2

// streamSupport remembers per model whether the server can stream its replies.
type streamSupport struct {
	mu     sync.Mutex
	models map[string]*streamRecord
}

type streamRecord struct {
	failures int
	// noUsage means that streamed replies came without token counts. That is a
	// reason not to stream, unless complete replies don't have them either.
	noUsage, neverUsage bool
}

func (s *streamSupport) record(model string) *streamRecord {
	if s.models == nil {
		s.models = map[string]*streamRecord{}
	}
	if s.models[model] == nil {
		s.models[model] = &streamRecord{}
	}
	return s.models[model]
}

func (s *streamSupport) use(model string) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.record(model)
	return r.failures < maxStreamFailures && (!r.noUsage || r.neverUsage)
}

func (s *streamSupport) streamed(model string, usage provider.Usage) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.record(model)
	r.failures = 0
	r.noUsage = !usage.Present
}

// complete notes a reply that was not streamed. The failures are those of the
// streamed attempts at the same call.
func (s *streamSupport) complete(model string, usage provider.Usage, failures int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	r := s.record(model)
	r.failures += failures
	r.neverUsage = !usage.Present
}

// streamRefused reports whether a server may have turned a request down because it
// asked for a stream. Servers word that differently, so it is any refusal that has
// no other known reason.
func streamRefused(err error) bool {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != "" || limitRefused(err) {
		return false
	}
	switch apiErr.StatusCode {
	case http.StatusUnauthorized, http.StatusPaymentRequired, http.StatusForbidden:
		return false
	case http.StatusNotImplemented:
		return true
	}
	return !provider.RetryableStatus(apiErr.StatusCode)
}

// readStream reads a streamed reply to its end. With an error it returns what
// arrived before it.
func readStream(r io.Reader, onDelta func(provider.Delta)) (provider.Response, error) {
	in := bufio.NewReader(r)
	for {
		next, err := in.Peek(1)
		if err != nil {
			return provider.Response{}, errors.Join(errStreamCut, notEOF(err))
		}
		if strings.TrimSpace(string(next)) != "" {
			break
		}
		if _, err := in.Discard(1); err != nil {
			return provider.Response{}, err
		}
	}
	if next, err := in.Peek(1); err == nil && next[0] == '{' {
		return readUnstreamed(in, onDelta)
	}
	var reply streamedReply
	for {
		line, readErr := in.ReadString('\n')
		done, err := reply.add(line, onDelta)
		switch {
		case err != nil:
			return reply.response(), errors.Join(err, notEOF(readErr))
		case done:
			return reply.response(), nil
		case readErr == io.EOF && reply.finishReason != "":
			return reply.response(), nil
		case readErr == io.EOF:
			return reply.response(), errStreamCut
		case readErr != nil:
			return reply.response(), readErr
		}
	}
}

func notEOF(err error) error {
	if err == io.EOF {
		return nil
	}
	return err
}

// readUnstreamed reads the reply of a server that ignored the wish for a stream.
func readUnstreamed(r io.Reader, onDelta func(provider.Delta)) (provider.Response, error) {
	var cr chatResponse
	err := json.NewDecoder(r).Decode(&cr)
	out := decodeResponse(cr)
	if err == nil {
		onDelta(provider.Delta{Text: out.Text, Reasoning: out.Reasoning})
	}
	return out, err
}

type streamedReply struct {
	id   string
	text strings.Builder
	// reasoning and reasoningAlt are the two names that servers have for the thinking.
	reasoning    strings.Builder
	reasoningAlt strings.Builder
	details      []json.RawMessage
	calls        []*streamedCall
	finishReason string
	usage        provider.Usage
}

type streamedCall struct {
	index     *int
	id, name  string
	arguments strings.Builder
}

type toolCallDelta struct {
	Index    *int       `json:"index"`
	ID       string     `json:"id"`
	Function toolCallFn `json:"function"`
}

type streamChunk struct {
	ID      string `json:"id"`
	Choices []struct {
		Delta struct {
			Content          string            `json:"content"`
			ReasoningContent looseText         `json:"reasoning_content"`
			Reasoning        looseText         `json:"reasoning"`
			ReasoningDetails []json.RawMessage `json:"reasoning_details"`
			ToolCalls        []toolCallDelta   `json:"tool_calls"`
		} `json:"delta"`
		FinishReason string `json:"finish_reason"`
	} `json:"choices"`
	Usage *usageWire      `json:"usage"`
	Error json.RawMessage `json:"error"`
}

// add reads one line of the stream and reports whether it was the last one.
func (r *streamedReply) add(line string, onDelta func(provider.Delta)) (bool, error) {
	data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
	if data = strings.TrimSpace(data); !ok || data == "" {
		return false, nil
	}
	if data == "[DONE]" {
		return true, nil
	}
	var chunk streamChunk
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return false, fmt.Errorf("openai chat stream: %w", err)
	}
	if len(chunk.Error) > 0 && string(chunk.Error) != "null" {
		return false, streamError(string(chunk.Error))
	}
	if chunk.ID != "" {
		r.id = chunk.ID
	}
	if chunk.Usage != nil {
		r.usage = normalizeUsage(chunk.Usage)
	}
	if len(chunk.Choices) == 0 {
		return false, nil
	}
	choice := chunk.Choices[0]
	reasoning := string(cmp.Or(choice.Delta.ReasoningContent, choice.Delta.Reasoning))
	r.text.WriteString(choice.Delta.Content)
	r.reasoning.WriteString(string(choice.Delta.ReasoningContent))
	r.reasoningAlt.WriteString(string(choice.Delta.Reasoning))
	r.details = joinDetails(r.details, choice.Delta.ReasoningDetails)
	onDelta(provider.Delta{Text: choice.Delta.Content, Reasoning: reasoning})
	for _, tc := range choice.Delta.ToolCalls {
		call := r.call(tc)
		if call.name == "" && tc.Function.Name != "" {
			call.name = tc.Function.Name
			onDelta(provider.Delta{Tool: call.name})
		}
		call.arguments.WriteString(tc.Function.Arguments)
	}
	if choice.FinishReason != "" {
		r.finishReason = choice.FinishReason
	}
	return false, nil
}

// call finds the tool call that a piece belongs to, or starts one. Servers mark the
// pieces by index, by ID or only by their order, and some give every call index 0.
func (r *streamedReply) call(tc toolCallDelta) *streamedCall {
	for i := len(r.calls) - 1; i >= 0; i-- {
		call := r.calls[i]
		sameID := tc.ID == "" || call.id == "" || tc.ID == call.id
		switch {
		case tc.Index != nil && call.index != nil:
			if *tc.Index == *call.index && sameID {
				call.id = cmp.Or(call.id, tc.ID)
				return call
			}
		case tc.ID != "" && tc.ID == call.id, tc.ID == "" && tc.Function.Name == "":
			return call
		}
	}
	call := &streamedCall{index: tc.Index, id: tc.ID}
	r.calls = append(r.calls, call)
	return call
}

func (r *streamedReply) response() provider.Response {
	out := provider.Response{
		ResponseID: r.id, Text: r.text.String(), Reasoning: cmp.Or(r.reasoning.String(), r.reasoningAlt.String()),
		FinishReason: r.finishReason, Usage: r.usage,
		Replay: reasoningFields{
			ReasoningContent: filled(r.reasoning.String()), Reasoning: filled(r.reasoningAlt.String()), ReasoningDetails: r.details,
		}.carried(),
	}
	for _, call := range r.calls {
		out.ToolCalls = append(out.ToolCalls, provider.ToolCall{ID: call.id, Name: call.name, Arguments: json.RawMessage(call.arguments.String())})
	}
	return out
}

func streamError(body string) error {
	if provider.IsContextLength(http.StatusBadRequest, body) {
		return &provider.APIError{Kind: provider.APIErrorContextLength, StatusCode: http.StatusBadRequest, Message: "openai chat: " + body}
	}
	return &serverStreamError{body: body}
}

// sseStream returns a streamed reply as one piece.
type sseStream struct {
	body    io.ReadCloser
	done    bool
	attempt *callAttempt
	origin  provider.Origin
}

func (s *sseStream) Next() (provider.Response, error) {
	if s.done {
		return provider.Response{}, fmt.Errorf("stream closed")
	}
	s.done = true
	resp, err := readStream(s.body, func(provider.Delta) {})
	resp.Replay = provider.SealReplay(s.origin, resp.Replay)
	return resp, s.attempt.end(resp, err)
}

func (s *sseStream) Close() error {
	closeErr := s.body.Close()
	if s.done || s.attempt.session.recorder == nil {
		s.done = true
		return closeErr
	}
	s.done = true
	return s.attempt.end(provider.Response{}, errors.Join(errStreamClosedEarly, closeErr))
}
