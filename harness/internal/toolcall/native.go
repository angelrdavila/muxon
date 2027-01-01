package toolcall

import (
	"errors"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// ErrMalformed means the model replied, but not with a tool call muxon can read.
var ErrMalformed = errors.New("malformed tool call")

// ErrNoToolCalls means the model replied with text and no tool call.
var ErrNoToolCalls = errors.New("no tool calls in response")

// MaxBatchCalls is the most native tool calls muxon runs from one reply.
const MaxBatchCalls = 8

// ParseNative extracts tool calls from a provider response.
// Every call is returned, however many there are; the caller runs at most MaxBatchCalls of them.
func ParseNative(resp provider.Response) (Outcome, error) {
	if len(resp.ToolCalls) == 0 {
		return Outcome{Text: resp.Text}, ErrNoToolCalls
	}
	return Outcome{Calls: resp.ToolCalls, Text: resp.Text}, nil
}
