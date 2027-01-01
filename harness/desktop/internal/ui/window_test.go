package ui

import (
	"bytes"
	"image/png"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

func TestWindowFillsTheScreen(t *testing.T) {
	w := open(t, Options{Version: "1.2.3"})
	side, _ := w.ui.Bounds("sidebar")
	work, _ := w.ui.Bounds("work")
	if side.H != screen.H || work.H != screen.H || side.W+work.W != screen.W || side.W != sidebarWidth {
		t.Errorf("sidebar %+v and main area %+v don't fill %+v", side, work, screen)
	}
}

func TestLogoAtTheTopOfTheSidebar(t *testing.T) {
	w := open(t, Options{Version: "1.2.3"})
	mark, ok := w.ui.Bounds("logo")
	side, _ := w.ui.Bounds("sidebar")
	if !ok || mark.W <= 0 || mark.H <= 0 {
		t.Fatalf("the logo is not on the screen: %+v", mark)
	}
	if mark.X < side.X || mark.Y < side.Y || mark.X+mark.W > side.X+side.W || mark.Y+mark.H > side.Y+side.H {
		t.Errorf("the logo at %+v is outside the sidebar %+v", mark, side)
	}
	if _, err := fluidui.DecodeSVG(logoMark); err != nil {
		t.Errorf("the mark does not draw: %v", err)
	}
	icon, err := png.Decode(bytes.NewReader(logoIcon))
	if err != nil {
		t.Fatalf("the taskbar icon is not a PNG: %v", err)
	}
	if b := icon.Bounds(); b.Dx() < 256 || b.Dy() < 256 {
		t.Errorf("the taskbar icon is %d×%d, too small for a taskbar", b.Dx(), b.Dy())
	}
}
