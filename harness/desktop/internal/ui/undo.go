package ui

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
)

const (
	undoWidth = 300
	// undoID is the ID of the button with its popover. The chat has at most one.
	undoID = "undo"
)

// undoAction is the button at the newest reply that takes back the last change of the
// session, after a popover said what that is. Its fields belong to the UI thread.
type undoAction struct {
	c *chatView
	// next says what an undo would do. It is empty when there is nothing to undo, while a
	// goal runs, and until [undoAction.look] is done.
	next string
	// at is the ID of the reply that has the button, or empty, and shown is what its popover
	// says.
	at, shown string
	looking   latest
}

// look finds out what an undo would do now. Call it whenever the session may have changed files.
func (a *undoAction) look() {
	a.forget()
	if a.c.chat.Status().Running {
		return
	}
	session := a.c.session
	a.looking.run(a.c, func(context.Context) func() {
		next, err := session.NextUndo()
		if err != nil && !errors.Is(err, checkpoint.ErrNone) && !errors.Is(err, app.ErrBusy) && !errors.Is(err, app.ErrClosed) {
			slog.Warn("find out what can be undone", "err", err)
		}
		return func() {
			if err != nil {
				return
			}
			for i, name := range next.Restored {
				next.Restored[i] = shownName(name)
			}
			for i, name := range next.Unsaved {
				next.Unsaved[i] = shownName(name)
			}
			a.next = app.DescribeNextUndo(next)
			a.place()
		}
	})
}

// forget takes the button away until the next look.
func (a *undoAction) forget() {
	a.looking.stop()
	a.next = ""
	a.place()
}

// draw follows the messages of the chat, and takes the button away while a goal runs.
func (a *undoAction) draw() {
	if a.c.chat.Status().Running {
		a.forget()
		return
	}
	a.place()
}

// place puts the button at the newest reply, and removes it from an older one.
func (a *undoAction) place() {
	at := ""
	if a.next != "" {
		at = newestReply(a.c.chat.Rows())
	}
	if at == a.at && a.next == a.shown {
		return
	}
	ui := a.c.w.ui
	if _, there := ui.Lookup(undoID); there {
		a.c.w.report("Remove the undo button", ui.Remove(undoID))
		forgetRemoved(ui)
	}
	a.at, a.shown = at, a.next
	if _, loaded := ui.Lookup(actionsID(at)); loaded {
		a.c.w.report("Show the undo button", ui.AddChildTree(actionsID(at), a.element()))
	}
}

// newestReply returns the ID of the reply that ends the chat, or "" when the last goal has
// none, because a button at the reply to an earlier goal seems to undo that one.
func newestReply(rows []*state.Row) string {
	for _, row := range slices.Backward(rows) {
		switch {
		case row.Kind == state.Goal:
			return ""
		case row.Kind == state.Reply && !row.Live:
			return row.ID
		}
	}
	return ""
}

// actionsID is the ID of the element with the buttons under a message.
func actionsID(row string) string { return row + "-actions" }

func (a *undoAction) element() fluidui.Element {
	const button, popover, inside = undoID + "-open", undoID + "-popover", undoWidth - 32
	return fluidui.FlexRow(
		iconButton(button, "Undo last change", "undo-2", nil).Trigger(popover),
		fluidui.NewPopover(fluidui.PopoverProps{
			Options: fluidui.PopoverOptions{AnchorID: button, Side: fluidui.PopoverTop, Align: fluidui.PopoverStart},
		}, fluidui.FlexColumn(
			fluidui.Text(a.shown).ID(undoID+"-about").FontSize(13).Width(fluidui.Px(inside)),
			fluidui.Button("Undo").Icon("undo-2").ID(undoID+"-confirm").Small().AlignSelf(fluidui.AlignEnd).OnClick(a.confirm),
		).Gap(12).WithBounds(fluidui.Rect{X: 16, Y: 16, W: inside})).
			ID(popover).AccessibleName("Undo last change").WithBounds(fluidui.Rect{W: undoWidth}),
	).ID(undoID).NoShrink()
}

func (a *undoAction) confirm() {
	a.c.undoLast(func(text string) { a.c.note(text, false) })
	a.c.focus()
}

// undoLast takes back the last change of the session. The chat and the Changes tab tell about
// it. When nothing was tried, only tell does.
func (c *chatView) undoLast(tell func(string)) {
	c.undo.forget()
	c.background(func() {
		res, err := c.session.Undo()
		c.post(func() {
			defer c.undo.look()
			if errors.Is(err, app.ErrBusy) {
				tell("Stop the goal before you undo its changes.")
				return
			}
			did, problem := app.DescribeUndo(res, err)
			if errors.Is(err, checkpoint.ErrNone) {
				tell(sentence(did[0]))
				c.w.changes.refresh()
				return
			}
			if problem != "" {
				c.note(sentence(problem), true)
				did = append(did, problem)
			}
			if err == nil && len(res.Restored) > 0 {
				c.chat.Undone()
				c.note(sentence(did[0]), false)
			}
			for i := range did {
				did[i] = sentence(did[i])
			}
			c.w.changes.say(strings.Join(did, "\n"))
			c.w.changes.refresh()
		})
	})
}
