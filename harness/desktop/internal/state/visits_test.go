package state

import (
	"slices"
	"testing"
)

func TestVisits(t *testing.T) {
	var v Visits
	if _, ok := v.Current(); ok || v.Has(0) || v.Has(1) || v.Has(-1) || len(v.Origins()) != 0 {
		t.Error("there is an address before the first one")
	}
	v.Go(1)
	at := func(want string, back, forward bool) {
		t.Helper()
		now, ok := v.Current()
		if !ok || now != parse(t, want) || v.Has(-1) != back || v.Has(1) != forward {
			t.Errorf("at %q, back: %v, forward: %v; want %q, %v, %v", now, v.Has(-1), v.Has(1), want, back, forward)
		}
	}
	v.Enter(parse(t, "localhost:1111"))
	at("localhost:1111", false, false)
	v.Enter(parse(t, "http://LOCALHOST:1111/"))
	at("localhost:1111", false, false)
	v.Enter(parse(t, "localhost:2222"))
	v.Enter(parse(t, "localhost:3333"))
	at("localhost:3333", true, false)
	v.Go(-2)
	at("localhost:1111", false, true)
	v.Go(-1)
	at("localhost:1111", false, true)
	v.Go(1)
	at("localhost:2222", true, true)
	if want := []string{"http://localhost:1111", "http://localhost:2222", "http://localhost:3333"}; !slices.Equal(v.Origins(), want) {
		t.Errorf("a page may lead to %q, want %q", v.Origins(), want)
	}
	v.Enter(parse(t, "localhost:4444"))
	at("localhost:4444", true, false)
	if want := []string{"http://localhost:1111", "http://localhost:2222", "http://localhost:4444"}; !slices.Equal(v.Origins(), want) {
		t.Errorf("a page may lead to %q, want %q", v.Origins(), want)
	}
}
