package state

import "testing"

func TestPages(t *testing.T) {
	var p Pages
	at := func(before, now, after string) {
		t.Helper()
		for steps, want := range map[int]string{-1: before, 0: now, 1: after} {
			if got, ok := p.Beside(steps); got != want || ok != (want != "") {
				t.Errorf("%d steps from here is %q, %t, want %q", steps, got, ok, want)
			}
		}
	}
	at("", "", "")
	p.Show("a.zz")
	at("", "a.zz", "")
	p.Show("b.zz")
	p.Show("c.zz")
	at("b.zz", "c.zz", "")
	p.Show("a.zz")
	at("", "a.zz", "b.zz")
	p.Show("b.zz")
	at("a.zz", "b.zz", "c.zz")
	p.Show("d.zz")
	at("c.zz", "d.zz", "")
}
