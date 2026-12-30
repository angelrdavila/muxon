package ui

import (
	"testing"
)

func TestWindowFillsTheScreen(t *testing.T) {
	w := open(t, Options{Version: "1.2.3"})
	side, _ := w.ui.Bounds("sidebar")
	work, _ := w.ui.Bounds("work")
	if side.H != screen.H || work.H != screen.H || side.W+work.W != screen.W || side.W != sidebarWidth {
		t.Errorf("sidebar %+v and main area %+v don't fill %+v", side, work, screen)
	}
}
