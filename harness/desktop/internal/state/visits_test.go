package state

import (
	"slices"
	"strings"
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

// TestVisitsOfServedPages writes each history as its addresses in order, with the current
// one in brackets.
func TestVisitsOfServedPages(t *testing.T) {
	const page, other = "http://127.0.0.1:9999/secret/1/", "http://127.0.0.1:9999/secret/2/"
	for _, tt := range []struct {
		name string
		do   func(v *Visits)
		want string
		// after is what is left when the server ended.
		after string
	}{
		{"only a page", func(v *Visits) { v.Show(parse(t, page)) }, "[" + page + "]", ""},
		{"after an address", func(v *Visits) { v.Enter(parse(t, "a.zz")); v.Show(parse(t, page)) },
			"https://a.zz/ [" + page + "]", "[https://a.zz/]"},
		{"nothing is forgotten", func(v *Visits) {
			v.Enter(parse(t, "a.zz"))
			v.Enter(parse(t, "b.zz"))
			v.Go(-1)
			v.Show(parse(t, page))
		}, "https://a.zz/ [" + page + "] https://b.zz/", "[https://a.zz/] https://b.zz/"},
		{"the same page again", func(v *Visits) { v.Show(parse(t, page)); v.Show(parse(t, page)) }, "[" + page + "]", ""},
		{"a page before the current address", func(v *Visits) {
			v.Show(parse(t, page))
			v.Enter(parse(t, "a.zz"))
			v.Show(parse(t, page))
		}, "https://a.zz/ [" + page + "]", "[https://a.zz/]"},
		{"a page after the current address", func(v *Visits) {
			v.Enter(parse(t, "a.zz"))
			v.Show(parse(t, page))
			v.Show(parse(t, other))
			v.Go(-2)
			v.Show(parse(t, other))
		}, "https://a.zz/ [" + other + "] " + page, "[https://a.zz/]"},
		{"only the address after the pages is left", func(v *Visits) {
			v.Show(parse(t, page))
			v.Show(parse(t, other))
			v.Enter(parse(t, "a.zz"))
			v.Go(-1)
		}, page + " [" + other + "] https://a.zz/", "[https://a.zz/]"},
		{"the user is elsewhere", func(v *Visits) {
			v.Enter(parse(t, "a.zz"))
			v.Show(parse(t, page))
			v.Enter(parse(t, "b.zz"))
			v.Enter(parse(t, "c.zz"))
			v.Go(-1)
		}, "https://a.zz/ " + page + " [https://b.zz/] https://c.zz/", "https://a.zz/ [https://b.zz/] https://c.zz/"},
		{"an address on the server that the user typed", func(v *Visits) {
			v.Enter(parse(t, "a.zz"))
			v.Show(parse(t, page))
			v.Enter(parse(t, page+"files/style.css"))
		}, "https://a.zz/ " + page + " [" + page + "files/style.css]", "[https://a.zz/]"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			var v Visits
			tt.do(&v)
			if got := written(&v); got != tt.want {
				t.Errorf("got  %s\nwant %s", got, tt.want)
			}
			v.EndServer()
			if got := written(&v); got != tt.after {
				t.Errorf("after the end of the server\ngot  %s\nwant %s", got, tt.after)
			}
			if v.EndServer(); written(&v) != tt.after || v.Served(parse(t, page)) {
				t.Errorf("a second end changed it to %s", written(&v))
			}
		})
	}
}

func written(v *Visits) string {
	now, _ := v.Current()
	var all []string
	for i, a := range v.all {
		text := a.String()
		if i == v.at && a == now {
			text = "[" + text + "]"
		}
		all = append(all, text)
	}
	return strings.Join(all, " ")
}

func TestServedPagesAndOthersDontLeadToEachOther(t *testing.T) {
	const page = "http://localhost:9999/secret/1/"
	var v Visits
	v.Enter(parse(t, "http://localhost:1111"))
	v.Show(parse(t, page))
	v.Enter(parse(t, "localhost:2222"))
	own, served := []string{"http://localhost:1111", "http://localhost:2222"}, []string{"http://localhost:9999"}
	for _, want := range [][]string{own, served, own} {
		if got := v.Origins(); !slices.Equal(got, want) {
			now, _ := v.Current()
			t.Errorf("%s may lead to %q, want %q", now, got, want)
		}
		v.Go(-1)
	}
}
