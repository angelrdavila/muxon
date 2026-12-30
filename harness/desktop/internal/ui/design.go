package ui

import (
	"errors"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

// designButton starts the goal that writes or updates the design file of the project. Its
// fields belong to the UI thread.
type designButton struct {
	c     *chatView
	label *fluidui.Property[string]
	// idle is unset while a goal runs.
	idle *fluidui.Property[bool]
	// reads counts how often the label was read, so that only the last one counts.
	reads int
}

func newDesignButton(c *chatView) *designButton {
	return &designButton{c: c, label: fluidui.NewProperty(c.session.DesignGoal()), idle: fluidui.NewProperty(!c.session.Running())}
}

func (b *designButton) element() fluidui.Element {
	return fluidui.Button("").BindText(b.label).Icon("palette").ID("design").Variant(fluidui.Ghost).Small().
		MaxWidth(fluidui.Px(280)).WithTooltip("Have the model write down how your project looks").
		BindEnabled(b.idle).OnClick(b.start)
}

// draw follows the goal of the chat, which may have written the file.
func (b *designButton) draw(running bool) {
	if !running && !b.idle.Get() {
		b.refresh()
	}
	b.idle.Set(!running)
}

// refresh looks again which file the project has.
func (b *designButton) refresh() {
	b.reads++
	read := b.reads
	b.c.background(func() {
		goal := b.c.session.DesignGoal()
		b.c.post(func() {
			if read == b.reads {
				b.label.Set(goal)
			}
		})
	})
}

func (b *designButton) start() {
	c := b.c
	err := c.session.WriteDesign()
	switch {
	case errors.Is(err, app.ErrUntrusted):
		c.w.askTrust(c.session, b.start)
	case c.w.offerWorktree(c, err, func(c *chatView, _ string) { c.design.start() }):
	case err != nil:
		c.w.report(b.label.Get(), err)
	default:
		c.scroller.JumpToLatest()
		c.w.report("Focus", c.prompt.Focus())
	}
}
