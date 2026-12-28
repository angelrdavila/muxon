// Package event defines the billing events that gateways report.
package event

import (
	"fmt"
	"time"
)

// Kind says whether an event adds to or takes from what a customer owes.
type Kind string

// The kinds of event a gateway reports.
const (
	Charge Kind = "charge"
	Refund Kind = "refund"
)

// Event is one line of a gateway export.
type Event struct {
	Source   string    `json:"source"`
	ID       string    `json:"id"`
	Customer string    `json:"customer"`
	Invoice  string    `json:"invoice"`
	Kind     Kind      `json:"kind"`
	Cents    int64     `json:"cents"`
	At       time.Time `json:"at"`
}

// Signed returns the amount with the sign it has on the customer's balance.
func (e Event) Signed() int64 {
	if e.Kind == Refund {
		return -e.Cents
	}
	return e.Cents
}

// Validate reports the first problem with the event.
func (e Event) Validate() error {
	switch {
	case e.Source == "" || e.ID == "":
		return fmt.Errorf("event has no source or id")
	case e.Customer == "":
		return fmt.Errorf("event %s/%s: no customer", e.Source, e.ID)
	case e.Kind != Charge && e.Kind != Refund:
		return fmt.Errorf("event %s/%s: unknown kind %q", e.Source, e.ID, e.Kind)
	case e.Cents <= 0:
		return fmt.Errorf("event %s/%s: amount must be positive", e.Source, e.ID)
	case e.At.IsZero():
		return fmt.Errorf("event %s/%s: no time", e.Source, e.ID)
	}
	return nil
}
