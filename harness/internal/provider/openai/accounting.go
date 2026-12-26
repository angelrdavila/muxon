package openai

import (
	"errors"
	"fmt"
	"net/http"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
)

type callSession struct {
	identity provider.CallIdentity
	recorder provider.CallRecorder
	api      string
	modelID  string
	attempt  int
}

type callAttempt struct {
	session *callSession
	record  provider.CallRecord
	done    bool
}

type callRecordError struct {
	err error
}

func (e *callRecordError) Error() string {
	return fmt.Sprintf("record provider call: %v", e.err)
}

func (e *callRecordError) Unwrap() error {
	return e.err
}

func newCallSession(req provider.Request, api string) (*callSession, error) {
	if req.CallRecorder != nil {
		identity := req.Call
		if identity.RequestID == "" || identity.CellID == "" || identity.Role == "" || identity.CallID == "" {
			return nil, fmt.Errorf("provider: call recorder requires request, cell, role, and call identity")
		}
	}
	return &callSession{
		identity: req.Call,
		recorder: req.CallRecorder,
		api:      api,
		modelID:  req.ModelID,
	}, nil
}

func (s *callSession) start() *callAttempt {
	s.attempt++
	return &callAttempt{
		session: s,
		record: provider.CallRecord{
			CallIdentity: s.identity,
			Attempt:      s.attempt,
			API:          s.api,
			ModelID:      s.modelID,
			StartedAt:    time.Now().UTC(),
		},
	}
}

func (a *callAttempt) end(resp provider.Response, attemptErr error) error {
	if a.done {
		return attemptErr
	}
	a.done = true
	a.record.EndedAt = time.Now().UTC()
	a.record.Outcome = provider.CallOutcomeSuccess
	if attemptErr != nil {
		a.record.Outcome = provider.CallOutcomeFailure
		a.record.Error = attemptErr.Error()
	}
	a.record.ProviderResponseID = resp.ResponseID
	a.record.FinishReason = resp.FinishReason
	a.record.Usage = resp.Usage
	if a.session.recorder == nil {
		return attemptErr
	}
	if err := a.session.recorder.RecordCall(a.record); err != nil {
		recordErr := &callRecordError{err: err}
		if attemptErr != nil {
			return errors.Join(attemptErr, recordErr)
		}
		return recordErr
	}
	return attemptErr
}

func providerRequestID(header http.Header) string {
	if id := header.Get("X-Request-ID"); id != "" {
		return id
	}
	return header.Get("Request-ID")
}
