package openai

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

var errStreamClosedEarly = errors.New("openai chat stream closed before terminal chunk")

type sseStream struct {
	body    io.ReadCloser
	reader  *bufio.Reader
	done    bool
	acc     provider.Response
	attempt *callAttempt
}

func newSSEStream(body io.ReadCloser, attempt *callAttempt) *sseStream {
	return &sseStream{body: body, reader: bufio.NewReader(body), attempt: attempt}
}

func (s *sseStream) Next() (provider.Response, error) {
	if s.done {
		return provider.Response{}, fmt.Errorf("stream closed")
	}
	for {
		line, readErr := s.reader.ReadString('\n')
		terminal, lineErr := s.consume(line)
		if lineErr != nil {
			s.done = true
			if readErr != nil && readErr != io.EOF {
				lineErr = errors.Join(readErr, lineErr)
			}
			return s.acc, s.finish(lineErr)
		}
		if readErr != nil {
			s.done = true
			if readErr == io.EOF {
				return s.acc, s.finish(nil)
			}
			return s.acc, s.finish(readErr)
		}
		if terminal {
			s.done = true
			return s.acc, s.finish(nil)
		}
	}
}

func (s *sseStream) consume(line string) (bool, error) {
	line = strings.TrimSpace(line)
	if line == "" || strings.HasPrefix(line, ":") {
		return false, nil
	}
	if !strings.HasPrefix(line, "data: ") {
		return false, nil
	}
	data := strings.TrimPrefix(line, "data: ")
	if data == "[DONE]" {
		return true, nil
	}
	var chunk struct {
		ID      string `json:"id"`
		Choices []struct {
			Delta struct {
				Content   string         `json:"content"`
				ToolCalls []toolCallWire `json:"tool_calls"`
			} `json:"delta"`
			FinishReason string `json:"finish_reason"`
		} `json:"choices"`
		Usage *usageWire `json:"usage"`
	}
	if err := json.Unmarshal([]byte(data), &chunk); err != nil {
		return false, err
	}
	if chunk.ID != "" {
		s.acc.ResponseID = chunk.ID
	}
	if len(chunk.Choices) > 0 {
		d := chunk.Choices[0].Delta
		s.acc.Text += d.Content
		for _, tc := range d.ToolCalls {
			s.acc.ToolCalls = append(s.acc.ToolCalls, provider.ToolCall{
				ID:        tc.ID,
				Name:      tc.Function.Name,
				Arguments: json.RawMessage(tc.Function.Arguments),
			})
		}
		if chunk.Choices[0].FinishReason != "" {
			s.acc.FinishReason = chunk.Choices[0].FinishReason
		}
	}
	if chunk.Usage != nil {
		s.acc.Usage = normalizeUsage(chunk.Usage)
	}
	return false, nil
}

func (s *sseStream) finish(streamErr error) error {
	if s.attempt == nil {
		return streamErr
	}
	attempt := s.attempt
	s.attempt = nil
	return attempt.end(s.acc, streamErr)
}

func (s *sseStream) Close() error {
	s.done = true
	closeErr := s.body.Close()
	if s.attempt == nil {
		return closeErr
	}
	if s.attempt.session.recorder == nil {
		s.attempt = nil
		return closeErr
	}
	terminalErr := error(errStreamClosedEarly)
	if closeErr != nil {
		terminalErr = errors.Join(terminalErr, closeErr)
	}
	return s.finish(terminalErr)
}
