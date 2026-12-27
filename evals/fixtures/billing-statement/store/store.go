// Package store keeps imported events.
package store

import (
	"encoding/json"
	"fmt"
	"io"
	"slices"
	"sync"

	"example.com/billing/event"
)

// Store holds every imported event once. It is safe for concurrent use.
type Store struct {
	mu     sync.RWMutex
	events []event.Event
	seen   map[string]bool
}

// New returns an empty store.
func New() *Store {
	return &Store{seen: map[string]bool{}}
}

// Add stores the events it hasn't seen before and returns how many there were.
func (s *Store) Add(events ...event.Event) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	added := 0
	for _, e := range events {
		key := eventKey(e)
		if s.seen[key] {
			continue
		}
		s.seen[key] = true
		s.events = append(s.events, e)
		added++
	}
	return added
}

func eventKey(e event.Event) string {
	return fmt.Sprintf("%s|%s|%s|%d|%s", e.Customer, e.Invoice, e.Kind, e.Cents, e.At.Format("2006-01-02"))
}

// ForCustomer returns a copy of one customer's events in import order.
func (s *Store) ForCustomer(id string) []event.Event {
	s.mu.RLock()
	defer s.mu.RUnlock()
	var out []event.Event
	for _, e := range s.events {
		if e.Customer == id {
			out = append(out, e)
		}
	}
	return out
}

// Len returns the number of stored events.
func (s *Store) Len() int {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return len(s.events)
}

type snapshot struct {
	Version int           `json:"version"`
	Events  []event.Event `json:"events"`
}

const snapshotVersion = 1

// Save writes the store as JSON.
func (s *Store) Save(w io.Writer) error {
	s.mu.RLock()
	snap := snapshot{Version: snapshotVersion, Events: slices.Clone(s.events)}
	s.mu.RUnlock()
	return json.NewEncoder(w).Encode(snap)
}

// Load reads a store that Save wrote.
func Load(r io.Reader) (*Store, error) {
	var snap snapshot
	if err := json.NewDecoder(r).Decode(&snap); err != nil {
		return nil, fmt.Errorf("load store: %w", err)
	}
	if snap.Version != snapshotVersion {
		return nil, fmt.Errorf("load store: unknown version %d", snap.Version)
	}
	s := New()
	s.events = snap.Events
	return s, nil
}
