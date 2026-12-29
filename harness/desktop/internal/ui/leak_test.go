package ui

import (
	"reflect"
	"testing"
	"unsafe"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
)

// fillNotes does what drawing on a graphics card does.
func fillNotes(t *testing.T, ui *fluidui.UI, widgets ...*fluidui.Widget) {
	t.Helper()
	field := reflect.ValueOf(ui).Elem().FieldByName("reuseOwn")
	if !field.IsValid() || field.Type() != reflect.TypeFor[map[*fluidui.Widget]uint64]() {
		t.Fatal("FluidUI has no reuseOwn map any more")
	}
	notes := map[*fluidui.Widget]uint64{}
	for _, w := range widgets {
		notes[w] = 1
	}
	*(*map[*fluidui.Widget]uint64)(unsafe.Pointer(field.UnsafeAddr())) = notes
}

// This fails when a new FluidUI keeps its notes elsewhere. Check then if it still
// leaks removed messages, and fix or delete forgetRemoved.
func TestForgetRemovedWidgets(t *testing.T) {
	ui := fluidui.NewUI()
	if err := ui.AddTree(fluidui.FlexColumn(fluidui.Text("stays").ID("stays"), fluidui.Text("goes").ID("goes")).ID("root")); err != nil {
		t.Fatal(err)
	}
	stays, _ := ui.Lookup("stays")
	goes, _ := ui.Lookup("goes")
	fillNotes(t, ui, stays, goes)
	if err := ui.RemoveTree("goes"); err != nil {
		t.Fatal(err)
	}
	if got := forgetRemoved(ui); got != 1 {
		t.Errorf("forgetRemoved() = %d, want 1", got)
	}
	notes := drawNotes(ui)
	if _, ok := notes[stays]; !ok || len(notes) != 1 {
		t.Errorf("%d notes left, want the one of the widget that stays", len(notes))
	}
}
