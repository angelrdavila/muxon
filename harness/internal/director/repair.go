package director

import (
	"errors"
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/toolcall"
)

// providerFailure reports whether a provider call failed on the server side,
// such as a gateway error or a model whose reply is unusable, and the calls'
// own retries could not recover it. The spec says a server error may get a
// different provider; other failures, such as a refusal or a wrong key, stay
// the same however the request is sent.
func providerFailure(err error) bool {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode < 500 {
		return false
	}
	return apiErr.Kind != provider.APIErrorRefused
}

func repairableToolErr(err error) bool {
	return errors.Is(err, toolcall.ErrNoToolCalls) || errors.Is(err, toolcall.ErrMalformed)
}

// RepairState tracks one repair attempt per parse streak.
type RepairState struct {
	Pending bool
	Used    bool
	LastErr string
}

// ShouldRepair returns true when a repair turn is allowed.
func (r *RepairState) ShouldRepair(err error) bool {
	if err == nil {
		r.Pending = false
		r.LastErr = ""
		return false
	}
	if r.Used {
		return false
	}
	r.Pending = true
	r.LastErr = err.Error()
	return true
}

// RepairMessage builds the user message for a repair turn.
// When parallel is set, the model may send a batch up to the native limit.
func (r *RepairState) RepairMessage(parallel bool) provider.Message {
	r.Used = true
	how := "Emit one valid tool call."
	if parallel {
		how = fmt.Sprintf("Emit at most %d valid tool calls.", toolcall.MaxBatchCalls)
	}
	return provider.Message{
		Role:    "user",
		Content: fmt.Sprintf("Tool call schema error: %s. %s", r.LastErr, how),
	}
}

// ConsecutiveFailure is true after repair was used and still failing.
func (r *RepairState) ConsecutiveFailure(err error) bool {
	return err != nil && r.Used
}
