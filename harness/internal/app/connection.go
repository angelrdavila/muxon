package app

import (
	"github.com/angelrdavila/muxon/harness/internal/router"
)

// Connection is what the next goal uses.
func (s *Session) Connection() Connection {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.conn
}

// SetConnection changes the provider or model of the next goals. A running goal
// keeps its own.
func (s *Session) SetConnection(conn Connection) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if conn.ProviderID != s.conn.ProviderID || conn.Model != s.conn.Model {
		s.escalate = ""
	}
	conn.incognito = s.Incognito()
	s.conn = conn
}

// Escalate makes the next goal use the provider's stronger model and returns its
// name. The error says why there is none.
func (s *Session) Escalate() (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	worker, err := router.ResolveWorker(s.conn.Manifest, "")
	if err != nil {
		return "", err
	}
	stronger, err := router.ResolveEscalated(s.conn.Manifest, worker)
	if err != nil {
		return "", err
	}
	s.escalate = stronger.Model.Model
	return s.escalate, nil
}

// Escalating is the stronger model that the next goal uses, or "".
func (s *Session) Escalating() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.escalate
}

// CancelEscalation undoes [Session.Escalate].
func (s *Session) CancelEscalation() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.escalate = ""
}

// SetAutoEscalation says whether a goal that is stuck may switch to the stronger
// model by itself. It may, unless this turned it off.
func (s *Session) SetAutoEscalation(on bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.stayOnModel = !on
	if !on {
		s.escalate = ""
	}
}
