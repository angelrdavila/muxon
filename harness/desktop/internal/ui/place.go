package ui

import (
	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// The values of a [placePicker].
const (
	inFolder   = "folder"
	inWorktree = "worktree"
)

// placePicker lets the user choose where a new session works: in the folder of the project, or
// in a worktree that it gets with its first goal. Its fields belong to the UI thread.
type placePicker struct {
	c     *chatView
	value *fluidui.Property[string]
	// shown is unset once the session has its place, and where there can't be a worktree.
	shown *fluidui.Property[bool]
	// making is set while the worktree is being made, and ready is the opposite.
	making, ready *fluidui.Property[bool]
}

func newPlacePicker(c *chatView) *placePicker {
	p := &placePicker{
		c: c, value: fluidui.NewProperty(inFolder), shown: fluidui.NewProperty(false),
		making: fluidui.NewProperty(false), ready: fluidui.NewProperty(true),
	}
	p.draw()
	return p
}

func (p *placePicker) element() fluidui.Element {
	return fluidui.FlexRow(
		fluidui.Select().ID("place").AccessibleName("Where this session works").Options([]fluidui.SelectOption{
			{Value: inFolder, Label: "Project folder", Icons: fluidui.IconSlots{Leading: lucide.Folder}},
			{Value: inWorktree, Label: "New worktree", Icons: fluidui.IconSlots{Leading: lucide.GitBranchPlus}},
		}).Width(fluidui.Px(168)).BindValue(p.value).BindVisible(p.shown).OnChange(func(value string) { p.choose(value == inWorktree) }).
			WithTooltip("A worktree is a copy of the project on a branch of its own, from the last commit. It is made when you send the first goal"),
		fluidui.Text("Making a worktree…").ID("place-making").FontSize(12).Muted().BindVisible(p.making),
	).Align(fluidui.AlignCenter)
}

// draw shows the present choice while there is one.
func (p *placePicker) draw() {
	value := inFolder
	if p.c.inWorktree {
		value = inWorktree
	}
	p.value.Set(value)
	p.shown.Set(!p.c.moving && p.c.canMove())
	p.making.Set(p.c.moving)
	p.ready.Set(!p.c.moving)
}

// choose sets the place because the user picked it.
func (p *placePicker) choose(worktree bool) {
	p.c.inWorktree, p.c.placed = worktree, true
	p.draw()
}

// isNew reports whether the session had no goal yet, so that it can still work somewhere else.
func (l *liveSession) isNew() bool {
	return l.session.Title() == "" && l.session.Worktree() == nil
}

func (l *liveSession) canMove() bool {
	return l.isNew() && app.CouldHaveWorktree(l.session.Workspace())
}

// wantsWorktree reports whether the next goal starts in a new worktree.
func (l *liveSession) wantsWorktree() bool { return l.inWorktree && l.canMove() }

// placeNew follows a change of the setting for new sessions. The open session is one if it has
// no goal, unless the user chose its place.
func (w *Window) placeNew(worktree bool) {
	if c := w.chat; c != nil && c.isNew() && !c.placed {
		c.inWorktree = worktree
		c.place.draw()
	}
}
