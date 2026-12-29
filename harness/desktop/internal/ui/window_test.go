package ui

import (
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

var screen = fluidui.Rect{W: 1280, H: 820}

// open lays the window out without a screen.
func open(t *testing.T, opt Options) *Window {
	t.Helper()
	w := NewWindow(opt)
	w.ui = fluidui.NewUI()
	full := fluidui.Percent(100)
	if err := w.ui.AddTree(w.content().Width(full).Height(full)); err != nil {
		t.Fatal(err)
	}
	w.layout(t)
	return w
}

func (w *Window) layout(t *testing.T) {
	t.Helper()
	w.ui.Flush()
	if err := w.ui.Layout(screen); err != nil {
		t.Fatal(err)
	}
}

func TestWindowFillsTheScreen(t *testing.T) {
	w := open(t, Options{Version: "1.2.3"})
	side, _ := w.ui.Bounds("sidebar")
	main, _ := w.ui.Bounds("main")
	if side.H != screen.H || main.H != screen.H || side.W+main.W != screen.W {
		t.Errorf("sidebar %+v and main area %+v don't fill %+v", side, main, screen)
	}
}
