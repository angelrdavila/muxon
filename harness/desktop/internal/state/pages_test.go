package state

import (
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func TestPages(t *testing.T) {
	var p Pages
	at := func(before, now, after string) {
		t.Helper()
		for steps, want := range map[int]string{-1: before, 0: now, 1: after} {
			if got, ok := p.Beside(steps); got.File != want || ok != (want != "") {
				t.Errorf("%d steps from here is %q, %t, want %q", steps, got.File, ok, want)
			}
		}
	}
	show := func(file, url string) { p.Show(app.PreviewOpened{Path: "same.zz", File: file, URL: url}) }
	at("", "", "")
	show("a.zz", "1")
	at("", "a.zz", "")
	show("b.zz", "1")
	show("c.zz", "1")
	at("b.zz", "c.zz", "")
	show("a.zz", "2")
	at("", "a.zz", "b.zz")
	if now, _ := p.Beside(0); now.URL != "2" {
		t.Errorf("the page has the address %q of before", now.URL)
	}
	show("b.zz", "1")
	at("a.zz", "b.zz", "c.zz")
	show("d.zz", "1")
	at("c.zz", "d.zz", "")
}
