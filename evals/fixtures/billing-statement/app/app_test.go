package app

import (
	"path/filepath"
	"testing"
	"time"

	"example.com/billing/customer"
	"example.com/billing/store"
)

func TestMarchStatement(t *testing.T) {
	a := &App{
		Store: store.New(),
		Customers: customer.NewDirectory(
			customer.Customer{ID: "c-7", Name: "Hafen GmbH", UTCOffsetMinutes: 120},
			customer.Customer{ID: "c-9", Name: "Pier 9", UTCOffsetMinutes: -480},
		),
	}
	for _, name := range []string{"march.csv", "march-late.csv"} {
		if _, err := a.ImportFile(filepath.Join("testdata", name)); err != nil {
			t.Fatal(err)
		}
	}
	s, err := a.Statement("c-7", 2026, time.March)
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name      string
		got, want int64
	}{
		{"opening", s.Opening, 90000},
		{"charges", s.Charges, 204040},
		{"refunds", s.Refunds, 11040},
		{"closing", s.Closing, 283000},
	} {
		if check.got != check.want {
			t.Errorf("%s = %d, want %d", check.name, check.got, check.want)
		}
	}
}
