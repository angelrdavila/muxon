package store

import (
	"bytes"
	"testing"
	"time"

	"example.com/billing/event"
)

func TestAddSkipsRepeats(t *testing.T) {
	e := event.Event{Source: "stripe", ID: "1", Customer: "c-1", Kind: event.Charge, Cents: 5, At: time.Unix(0, 0)}
	s := New()
	if got := s.Add(e, e); got != 1 {
		t.Fatalf("Add() = %d, want 1", got)
	}
	if got := s.Add(e); got != 0 || s.Len() != 1 {
		t.Fatalf("second Add() = %d with %d events", got, s.Len())
	}
}

func TestSaveAndLoad(t *testing.T) {
	s := New()
	s.Add(event.Event{Source: "stripe", ID: "1", Customer: "c-1", Kind: event.Charge, Cents: 5, At: time.Unix(0, 0).UTC()})
	var buf bytes.Buffer
	if err := s.Save(&buf); err != nil {
		t.Fatal(err)
	}
	loaded, err := Load(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if got := loaded.ForCustomer("c-1"); len(got) != 1 || got[0] != s.ForCustomer("c-1")[0] {
		t.Fatalf("loaded = %+v", got)
	}
}
