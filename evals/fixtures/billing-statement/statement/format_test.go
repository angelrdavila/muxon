package statement

import (
	"strings"
	"testing"
	"time"

	"example.com/billing/customer"
	"example.com/billing/event"
)

func TestFormat(t *testing.T) {
	got := Format(Statement{
		Customer: customer.Customer{ID: "c-1", Name: "Acme"},
		Year:     2026, Month: time.March, Opening: -5, Closing: 1195,
		Lines: []event.Event{
			{Kind: event.Charge, Invoice: "INV-1", Cents: 1300, At: time.Date(2026, 3, 2, 0, 0, 0, 0, time.UTC)},
			{Kind: event.Refund, Invoice: "INV-1", Cents: 100, At: time.Date(2026, 3, 3, 0, 0, 0, 0, time.UTC)},
		},
	})
	for _, want := range []string{"Acme: March 2026", "-0.05", "Mar 02 charge", "-1.00", "11.95"} {
		if !strings.Contains(got, want) {
			t.Errorf("missing %q in:\n%s", want, got)
		}
	}
}
