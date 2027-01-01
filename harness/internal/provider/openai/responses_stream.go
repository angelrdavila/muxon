package openai

import (
	"bufio"
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// encryptedReasoning asks for the reasoning in a form that can be sent back to a server
// that stores nothing.
const encryptedReasoning = "reasoning.encrypted_content"

// lostReasoning reports whether an item of an earlier reply is reasoning that only the
// server could look up.
func lostReasoning(item map[string]any) bool {
	if item["type"] != "reasoning" {
		return false
	}
	content, _ := item["encrypted_content"].(string)
	return content == ""
}

// reasoningRefused reports whether a server names reasoning as the reason for a refusal.
// Only the account and the model that wrote an encrypted one can read it, and a model that
// does not reason has none.
func reasoningRefused(err error) bool {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) || apiErr.Kind != "" || apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	text := strings.ToLower(apiErr.Message)
	return strings.Contains(text, "encrypted") || strings.Contains(text, "reasoning")
}

// adaptItems leaves reasoning out of the request if the server refused it, or may have. It
// reports whether there is a call to try without it.
func (t *reasoningTry) adaptItems(err error) bool {
	var apiErr *provider.APIError
	if t.use.leftOut || !t.carries && !reasoningRefused(err) || !errors.As(err, &apiErr) || apiErr.Kind != "" {
		return false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	t.use.leftOut = true
	return true
}

// looseText is a text in replies where some servers have another kind of value, which
// then counts as empty.
type looseText string

// UnmarshalJSON implements [json.Unmarshaler].
func (t *looseText) UnmarshalJSON(data []byte) error {
	var text string
	if json.Unmarshal(data, &text) == nil {
		*t = looseText(text)
	}
	return nil
}

type responsesError struct {
	Code    looseText `json:"code"`
	Message looseText `json:"message"`
}

func (e responsesError) asError() error {
	if err := planRefusal(http.StatusTooManyRequests, string(e.Code)); err != nil {
		return err
	}
	text := string(cmp.Or(e.Message, e.Code, "the server gave no reason"))
	if provider.IsContextLength(http.StatusBadRequest, string(e.Code)+" "+text) {
		return &provider.APIError{Kind: provider.APIErrorContextLength, StatusCode: http.StatusBadRequest, Message: "responses: " + text}
	}
	return fmt.Errorf("responses: %s", text)
}

// planRefusals are the codes with which OpenAI says that the plan of the user can't pay
// for a request. Asking again does not help. Other codes are errors like any other.
var planRefusals = map[string]string{
	"subscription_sharing_usage_limit_exceeded": "the usage that your ChatGPT plan allows is used up for now. See https://chatgpt.com/settings/usage, or use an API key or another provider",
	"subscription_sharing_user_not_eligible":    "this ChatGPT account can't use its plan in other apps. Use an API key or another provider",
}

func planRefusal(status int, code string) error {
	message, ok := planRefusals[code]
	if !ok {
		return nil
	}
	return &provider.APIError{Kind: provider.APIErrorRefused, StatusCode: status, Message: message}
}

// errorCode returns the code in an error reply, or "".
func errorCode(body string) string {
	var reply struct {
		Error struct {
			Code looseText `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal([]byte(body), &reply) != nil {
		return ""
	}
	return string(reply.Error.Code)
}

type responsesEvent struct {
	Type     string          `json:"type"`
	Delta    looseText       `json:"delta"`
	Item     json.RawMessage `json:"item"`
	Response *responsesBody  `json:"response"`
	Error    *responsesError `json:"error"`
	responsesError
}

// readResponsesStream reads a streamed reply to its end.
func readResponsesStream(r io.Reader, onDelta func(provider.Delta)) (provider.Response, error) {
	in := bufio.NewReader(r)
	// Items that are done, for servers whose last event leaves them out.
	var items []json.RawMessage
	for {
		line, readErr := in.ReadString('\n')
		if whole := bytes.TrimSpace([]byte(line)); len(whole) > 0 && whole[0] == '{' {
			rest, err := io.ReadAll(in)
			if err != nil {
				return provider.Response{}, err
			}
			out, err := decodeResponses(append(whole, rest...))
			if err == nil {
				onDelta(provider.Delta{Text: out.Text})
			}
			return out, err
		}
		data, ok := strings.CutPrefix(strings.TrimSpace(line), "data:")
		if data = strings.TrimSpace(data); ok && data != "" && data != "[DONE]" {
			var event responsesEvent
			if err := json.Unmarshal([]byte(data), &event); err != nil {
				return provider.Response{}, fmt.Errorf("responses stream: %w", err)
			}
			if out, done, err := event.read(&items, onDelta); done || err != nil {
				return out, err
			}
		}
		if readErr != nil {
			return provider.Response{}, errors.Join(errStreamCut, notEOF(readErr))
		}
	}
}

// read passes on what the event brings, and returns the reply once it is the last one.
func (e responsesEvent) read(items *[]json.RawMessage, onDelta func(provider.Delta)) (out provider.Response, done bool, err error) {
	switch e.Type {
	case "response.output_text.delta":
		onDelta(provider.Delta{Text: string(e.Delta)})
	case "response.reasoning_summary_text.delta", "response.reasoning_text.delta":
		onDelta(provider.Delta{Reasoning: string(e.Delta)})
	case "response.output_item.added":
		var item struct{ Type, Name string }
		if json.Unmarshal(e.Item, &item) == nil && item.Type == "function_call" {
			onDelta(provider.Delta{Tool: item.Name})
		}
	case "response.output_item.done":
		*items = append(*items, e.Item)
	case "response.completed", "response.incomplete", "response.failed":
		if e.Response == nil {
			return out, true, errors.New("responses stream: the last event has no reply")
		}
		if len(e.Response.Output) == 0 {
			e.Response.Output = *items
		}
		out, err = readResponses(*e.Response)
		if err == nil && e.Type == "response.failed" {
			err = responsesError{}.asError()
		}
		return out, true, err
	case "error":
		return out, true, cmp.Or(e.Error, &e.responsesError).asError()
	}
	return out, false, nil
}
