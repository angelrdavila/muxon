package ui

import (
	"fmt"
	"slices"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/recent"
	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
)

// sizeRows gives the project rows and their grips a height, since the test window has
// no font to measure them with.
func (w *testWindow) sizeRows() {
	w.t.Helper()
	for i := range w.projects.shown.projects {
		for _, id := range []string{fmt.Sprintf("project-row-%d", i), fmt.Sprintf("project-handle-%d", i)} {
			widget, ok := w.ui.Lookup(id)
			if !ok || widget.Flex == nil {
				w.t.Fatalf("the list has no %s to size; the window shows:\n%s", id, w.text())
			}
			widget.Flex.Height = fluidui.Px(28)
		}
	}
	w.layout()
}

// dragProject moves the grip fromID to the middle of toID, and checks that toID is the
// target of the drag before it lands.
func (w *testWindow) dragProject(fromID, toID string) {
	w.t.Helper()
	w.sizeRows()
	from, ok := w.ui.Bounds(fromID)
	if !ok || from.H == 0 {
		w.t.Fatalf("no sized %s: %+v", fromID, from)
	}
	to, ok := w.ui.Bounds(toID)
	if !ok || to.H == 0 {
		w.t.Fatalf("no sized %s: %+v", toID, to)
	}
	x, y := from.X+from.W/2, from.Y+from.H/2
	tx, ty := to.X+to.W/2, to.Y+to.H/2
	w.ui.PointerDown(x, y)
	w.ui.PointerMove(tx, ty)
	drag, active := w.ui.DragState()
	if !active || drag.Target != toID {
		w.t.Fatalf("dragging %s reached %q, active %t, want %s; from %+v, to %+v", fromID, drag.Target, active, toID, from, to)
	}
	w.ui.PointerUp(tx, ty)
	w.layout()
}

func TestMoveAProjectByDragging(t *testing.T) {
	w := openProjects(t, Options{})
	first, second, third := trustedFolder(t), trustedFolder(t), trustedFolder(t)
	saveSession(t, first, "1", "One")
	saveSession(t, second, "2", "Two")
	saveSession(t, third, "3", "Three")
	w.addProjects(first, second, third)
	w.lists("0: One 1: Two 2: Three")

	w.dragProject("project-handle-0", "project-row-2")
	w.lists("0: Two 1: Three 2: One")
	if got, err := recent.Projects(); err != nil || !slices.Equal(got, []string{second, third, first}) {
		t.Errorf("after dragging down: %v, %v", got, err)
	}

	w.dragProject("project-handle-2", "project-row-0")
	w.lists("0: One 1: Two 2: Three")
	if got, err := recent.Projects(); err != nil || !slices.Equal(got, []string{first, second, third}) {
		t.Errorf("after dragging up: %v, %v", got, err)
	}

	w.openProject(second)
	w.wait("the project to open", func() bool { return w.chat != nil && w.chat.session.Workspace() == second })
	w.lists("0: One 1: *" + state.Untitled + " Two 2: Three")
	if got, err := recent.Projects(); err != nil || !slices.Equal(got, []string{first, second, third}) {
		t.Errorf("after opening a project: %v, %v", got, err)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}
