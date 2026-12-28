// Package statement builds monthly customer statements.
package statement

import (
	"slices"
	"time"

	"example.com/billing/customer"
	"example.com/billing/event"
)

// Statement is one customer's month. Amounts are in cents.
type Statement struct {
	Customer customer.Customer
	Year     int
	Month    time.Month
	Opening  int64
	Lines    []event.Event
	Charges  int64
	Refunds  int64
	Closing  int64
}

// Build makes the statement for one month from all of a customer's events.
func Build(c customer.Customer, year int, month time.Month, events []event.Event) Statement {
	s := Statement{Customer: c, Year: year, Month: month}
	start := time.Date(year, month, 1, 0, 0, 0, 0, time.UTC)
	for _, e := range events {
		if e.At.Before(start) {
			s.Opening += e.Signed()
			continue
		}
		if e.At.Year() != year || e.At.Month() != month {
			continue
		}
		s.Lines = append(s.Lines, e)
		if e.Kind == event.Refund {
			s.Refunds += e.Cents
		} else {
			s.Charges += e.Cents
		}
	}
	slices.SortStableFunc(s.Lines, func(a, b event.Event) int {
		return a.At.Compare(b.At)
	})
	s.Closing = s.Opening + s.Charges - s.Refunds
	return s
}
