package ui

import (
	"testing"
)

func TestWindowFillsTheScreen(t *testing.T) {
	w := open(t, Options{Version: "1.2.3"})
	side, _ := w.ui.Bounds("sidebar")
	main, _ := w.ui.Bounds("main")
	if side.H != screen.H || main.H != screen.H || side.W+main.W != screen.W {
		t.Errorf("sidebar %+v and main area %+v don't fill %+v", side, main, screen)
	}
}
