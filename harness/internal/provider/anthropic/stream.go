package anthropic

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

var errStreamCut = errors.New("anthropic messages: the connection ended in the middle of a reply")

type streamEvent struct {
	Type         string            `json:"type"`
	Index        int               `json:"index"`
	Message      *messagesResponse `json:"message"`
	ContentBlock json.RawMessage   `json:"content_block"`
	Delta        struct {
		Type        string `json:"type"`
		Text        string `json:"text"`
		Thinking    string `json:"thinking"`
		Signature   string `json:"signature"`
		PartialJSON string `json:"partial_json"`
		StopReason  string `json:"stop_reason"`
		StopDetails *struct {
			Category string `json:"category"`
		} `json:"stop_details"`
	} `json:"delta"`
	Usage *usageWire `json:"usage"`
	Error *struct {
		Type    string `json:"type"`
		Message string `json:"message"`
	} `json:"error"`
}

// streamedBlock is a block of a reply while it arrives.
type streamedBlock struct {
	start                            json.RawMessage
	text, thinking, signature, input strings.Builder
}

// whole returns the block as a reply in one piece has it.
func (b *streamedBlock) whole() (json.RawMessage, error) {
	var fields map[string]json.RawMessage
	if err := json.Unmarshal(b.start, &fields); err != nil {
		return nil, fmt.Errorf("anthropic stream: %w", err)
	}
	for name, more := range map[string]string{"text": b.text.String(), "thinking": b.thinking.String(), "signature": b.signature.String()} {
		if more == "" {
			continue
		}
		var start string
		_ = json.Unmarshal(fields[name], &start)
		joined, err := json.Marshal(start + more)
		if err != nil {
			return nil, err
		}
		fields[name] = joined
	}
	if input := b.input.String(); input != "" {
		fields["input"] = toolInput(json.RawMessage(input))
	}
	return json.Marshal(fields)
}

// streamedReply puts the events of a streamed reply together.
type streamedReply struct {
	reply  messagesResponse
	blocks []*streamedBlock
	begun  bool
}

// readStream reads a streamed reply to its end. A server that ignored the wish for a stream
// has sent the reply in one piece.
func readStream(r io.Reader, onDelta func(provider.Delta)) (messagesResponse, error) {
	in := bufio.NewReader(r)
	var reply streamedReply
	for {
		line, readErr := in.ReadString('\n')
		if text := bytes.TrimSpace([]byte(line)); !reply.begun && len(text) > 0 && text[0] == '{' {
			rest, err := io.ReadAll(in)
			if err != nil {
				return messagesResponse{}, fmt.Errorf("anthropic messages: %w", err)
			}
			whole, err := readMessage(append([]byte(line), rest...))
			if err == nil {
				onDelta(provider.Delta{Text: whole.text()})
			}
			return whole, err
		}
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if data = strings.TrimSpace(data); ok && data != "" {
			done, err := reply.add([]byte(data), onDelta)
			if err != nil || done {
				return reply.reply, err
			}
		}
		if readErr == io.EOF {
			return reply.reply, errStreamCut
		}
		if readErr != nil {
			return reply.reply, fmt.Errorf("anthropic messages: %w", readErr)
		}
	}
}

// add reads one event and reports whether it was the last one.
func (r *streamedReply) add(data []byte, onDelta func(provider.Delta)) (bool, error) {
	var event streamEvent
	if err := json.Unmarshal(data, &event); err != nil {
		return false, fmt.Errorf("anthropic stream: %w", err)
	}
	r.begun = true
	switch event.Type {
	case "message_start":
		if event.Message != nil {
			r.reply = *event.Message
			r.reply.Content = nil
		}
	case "content_block_start":
		r.blocks = append(r.blocks, &streamedBlock{start: event.ContentBlock})
		var head struct{ Type, Name, Text string }
		if json.Unmarshal(event.ContentBlock, &head) == nil && head.Type == "tool_use" {
			onDelta(provider.Delta{Tool: head.Name})
		}
		onDelta(provider.Delta{Text: head.Text})
	case "content_block_delta":
		if event.Index < 0 || event.Index >= len(r.blocks) {
			return false, fmt.Errorf("anthropic stream: a piece of the unknown block %d", event.Index)
		}
		b, d := r.blocks[event.Index], event.Delta
		b.text.WriteString(d.Text)
		b.thinking.WriteString(d.Thinking)
		b.signature.WriteString(d.Signature)
		b.input.WriteString(d.PartialJSON)
		onDelta(provider.Delta{Text: d.Text, Reasoning: d.Thinking})
	case "message_delta":
		if event.Delta.StopReason != "" {
			r.reply.StopReason, r.reply.StopDetails = event.Delta.StopReason, event.Delta.StopDetails
		}
		r.reply.Usage = r.reply.Usage.updated(event.Usage)
	case "message_stop":
		for _, b := range r.blocks {
			whole, err := b.whole()
			if err != nil {
				return false, err
			}
			r.reply.Content = append(r.reply.Content, whole)
		}
		return true, nil
	case "error":
		if event.Error == nil {
			return false, errors.New("anthropic stream: the server failed and gave no reason")
		}
		return false, streamError(event.Error.Type, event.Error.Message)
	}
	return false, nil
}

// errorStatus has the status that a reply in one piece has for an error in a stream.
var errorStatus = map[string]int{
	"invalid_request_error": http.StatusBadRequest,
	"authentication_error":  http.StatusUnauthorized,
	"billing_error":         http.StatusPaymentRequired,
	"permission_error":      http.StatusForbidden,
	"not_found_error":       http.StatusNotFound,
	"request_too_large":     http.StatusRequestEntityTooLarge,
	"rate_limit_error":      http.StatusTooManyRequests,
}

func streamError(kind, message string) error {
	status, ok := errorStatus[kind]
	if !ok {
		status = http.StatusInternalServerError
	}
	return apiError(status, kind+": "+message)
}

// updated returns the counts with those of a later event in place of the earlier ones.
func (u *usageWire) updated(later *usageWire) *usageWire {
	if u == nil || later == nil {
		if u == nil {
			return later
		}
		return u
	}
	out := *u
	for _, field := range []struct{ to, from **int }{
		{&out.InputTokens, &later.InputTokens},
		{&out.OutputTokens, &later.OutputTokens},
		{&out.CacheReadTokens, &later.CacheReadTokens},
		{&out.CacheCreationTokens, &later.CacheCreationTokens},
	} {
		if *field.from != nil {
			*field.to = *field.from
		}
	}
	if later.OutputDetails != nil {
		out.OutputDetails = later.OutputDetails
	}
	return &out
}
