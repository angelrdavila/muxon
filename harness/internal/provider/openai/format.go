package openai

import (
	"errors"
	"net/http"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// maxFormatFailures is how many calls may fail with an output format and then work with a
// looser one, before muxon asks that model only for the looser one. An error that names
// the format counts as that many.
const maxFormatFailures = 2

// formatSupport remembers per model which output formats the server can't keep to.
type formatSupport struct {
	mu       sync.Mutex
	failures map[formatKey]int
}

type formatKey struct {
	model string
	kind  provider.ResponseFormatKind
}

// usable returns format, or the next looser one that the model has not failed with.
func (s *formatSupport) usable(model string, format provider.ResponseFormat) provider.ResponseFormat {
	s.mu.Lock()
	defer s.mu.Unlock()
	for format.Constrains() && s.failures[formatKey{model, format.Kind}] >= maxFormatFailures {
		format = format.Looser()
	}
	return format
}

func (s *formatSupport) failed(model string, kind provider.ResponseFormatKind, count int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.failures == nil {
		s.failures = map[formatKey]int{}
	}
	s.failures[formatKey{model, kind}] += count
}

// serverStreamError is a failure that the server reports inside a stream.
type serverStreamError struct{ body string }

func (e *serverStreamError) Error() string { return "openai chat stream: " + e.body }

// formatBlame is how likely the output format is the reason for a failure.
type formatBlame int

const (
	formatInnocent formatBlame = iota
	// formatFailed means that the server failed for a reason that it may not have said.
	formatFailed
	// formatSuspected means that the server refused the request without a known reason.
	formatSuspected
	// formatRefused means that the server named the format.
	formatRefused
)

// blameFormat judges the failure of a request with an output format. Servers that check a
// reply only when it is complete fail the call when the model wrote something else, and
// then the same request fails again. They have no common way to say so, so it is every
// failure of the server that has no other known reason.
func blameFormat(format provider.ResponseFormat, err error) formatBlame {
	var recordErr *callRecordError
	if !format.Constrains() || limitRefused(err) || errors.As(err, &recordErr) {
		return formatInnocent
	}
	var inStream *serverStreamError
	if errors.As(err, &inStream) {
		return formatFailed
	}
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) {
		return formatInnocent
	}
	if apiErr.Kind == provider.APIErrorConstraintRejected {
		return formatRefused
	}
	if apiErr.Kind != "" {
		return formatInnocent
	}
	switch apiErr.StatusCode {
	case http.StatusBadRequest, http.StatusUnprocessableEntity:
		return formatSuspected
	case http.StatusServiceUnavailable, http.StatusGatewayTimeout:
		return formatInnocent
	}
	if apiErr.StatusCode >= http.StatusInternalServerError {
		return formatFailed
	}
	return formatInnocent
}

// formatTry sends one call with ever looser output formats.
type formatTry struct {
	support *formatSupport
	model   string
	format  provider.ResponseFormat
	blamed  map[provider.ResponseFormatKind]int
}

func (s *formatSupport) try(req provider.Request) *formatTry {
	return &formatTry{
		support: s, model: req.ModelID, format: s.usable(req.ModelID, req.ResponseFormat),
		blamed: map[provider.ResponseFormatKind]int{},
	}
}

// loosen takes the next format if err can be about the present one. It reports whether the
// server turned the request down, so that the next one needs no wait.
func (t *formatTry) loosen(err error) bool {
	blame := blameFormat(t.format, err)
	if blame == formatInnocent {
		return false
	}
	t.blamed[t.format.Kind] = 1
	if blame == formatRefused {
		t.blamed[t.format.Kind] = maxFormatFailures
	}
	if blame == formatSuspected {
		t.format = provider.ResponseFormat{}
	} else {
		t.format = t.format.Looser()
	}
	return blame != formatFailed
}

// worked records that the call went through with the present format.
func (t *formatTry) worked() {
	for kind, count := range t.blamed {
		t.support.failed(t.model, kind, count)
	}
}
