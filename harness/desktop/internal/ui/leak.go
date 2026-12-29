package ui

import (
	"reflect"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

// forgetRemoved drops FluidUI's notes about widgets that are no longer in ui, and
// returns how many. FluidUI v3.2.0 keeps those, with everything the widgets hold,
// until the window closes. Call it on the UI thread after removing messages.
func forgetRemoved(ui *fluidui.UI) int {
	forgotten := 0
	notes := drawNotes(ui)
	for w := range notes {
		if now, ok := ui.Lookup(w.ID); !ok || now != w {
			delete(notes, w)
			forgotten++
		}
	}
	return forgotten
}

// drawNotes returns FluidUI's private map of what each widget last drew, or nil if
// this version has no such map.
func drawNotes(ui *fluidui.UI) map[*fluidui.Widget]uint64 {
	field := reflect.ValueOf(ui).Elem().FieldByName("reuseOwn")
	if !field.IsValid() || field.Type() != reflect.TypeFor[map[*fluidui.Widget]uint64]() {
		return nil
	}
	return *(*map[*fluidui.Widget]uint64)(unsafe.Pointer(field.UnsafeAddr())) //nolint:gosec // G103: the type is checked above
}
