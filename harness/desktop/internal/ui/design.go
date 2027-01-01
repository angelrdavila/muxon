package ui

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// designAction starts the goal that writes or updates the design file of the project. Its
// fields belong to the UI thread.
type designAction struct {
	c    *chatView
	idle *fluidui.Property[bool]
}

func newDesignAction(c *chatView) *designAction {
	return &designAction{c: c, idle: fluidui.NewProperty(!c.session.Running())}
}

// draw tracks whether a goal is running.
func (a *designAction) draw(running bool) { a.idle.Set(!running) }

func (a *designAction) start() {
	c := a.c
	if !a.idle.Get() {
		return
	}
	if c.wantsWorktree() {
		c.w.startInWorktree(c, designGoal())
		return
	}
	err := c.session.WriteDesign()
	switch {
	case errors.Is(err, app.ErrUntrusted):
		c.w.askTrust(c.session, a.start)
	case c.w.offerWorktree(c, err, designGoal()):
	case err != nil:
		c.w.report(c.session.DesignGoal(), err)
	default:
		c.toNewest()
		c.focus()
	}
}
