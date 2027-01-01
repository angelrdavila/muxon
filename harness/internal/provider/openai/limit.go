package openai

import (
	"errors"
	"net/http"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// limitField is the request field that carries the output limit.
type limitField int

const (
	limitMaxTokens limitField = iota
	limitMaxCompletionTokens
	limitNone
)

// outputLimits remembers per model which field the server accepts. Most servers
// know only max_tokens, and some models refuse it and want its successor.
type outputLimits struct {
	mu     sync.Mutex
	fields map[string]limitField
	// worked holds the models that accepted a limit in their field. A later
	// refusal is then about the number, not the name.
	worked map[string]bool
}

func (l *outputLimits) field(model string) limitField {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.fields[model]
}

func (l *outputLimits) nameWorked(model string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.worked[model]
}

func (l *outputLimits) remember(model string, field limitField) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.fields == nil {
		l.fields = make(map[string]limitField)
		l.worked = make(map[string]bool)
	}
	l.fields[model] = field
	l.worked[model] = field != limitNone
}

// withOutputLimit calls send with the field that the server accepts. When the
// server refuses the limit, it tries the other name, and then no limit.
func (c *Client) withOutputLimit(req provider.Request, send func(limitField) (provider.Response, error)) (provider.Response, error) {
	if req.MaxOutputTokens <= 0 {
		return send(limitNone)
	}
	first := c.limits.field(req.ModelID)
	noRoom := false
	for field := first; ; field++ {
		out, err := send(field)
		if err == nil && !noRoom {
			c.limits.remember(req.ModelID, field)
		}
		if field == limitNone || !limitRefused(err) {
			return out, err
		}
		noRoom = noRoom || contextLength(err)
		if !noRoom && c.limits.nameWorked(req.ModelID) {
			return out, err
		}
	}
}

// limitRefused reports whether err is about the output limit. That limit can also
// be too much for this one request, when a long prompt leaves no room for it.
func limitRefused(err error) bool {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) {
		return false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	return strings.Contains(apiErr.Message, "max_tokens") || strings.Contains(apiErr.Message, "max_completion_tokens")
}

func contextLength(err error) bool {
	var apiErr *provider.APIError
	return errors.As(err, &apiErr) && apiErr.Kind == provider.APIErrorContextLength
}
