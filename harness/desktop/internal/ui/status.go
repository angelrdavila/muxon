package ui

import (
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
)

var tones = map[state.Tone]fluidui.Tone{
	state.Plain: fluidui.ToneMuted, state.Good: fluidui.ToneSuccess, state.Warning: fluidui.ToneWarning, state.Bad: fluidui.ToneDestructive,
}

// statusLine shows the id of the open chat at the top of the window, and what the
// session does.
type statusLine struct {
	c *chatView
	// id is the chat id, which the user can give to an agent as context.
	id *fluidui.Property[string]
	// waiting is whether a request waits for the user.
	waiting *fluidui.Property[bool]
	// running counts the processes in the background, and some is whether there are any.
	running *fluidui.Property[string]
	some    *fluidui.Property[bool]
}

func newStatusLine(c *chatView) *statusLine {
	return &statusLine{
		c:  c,
		id: fluidui.NewProperty(""), waiting: fluidui.NewProperty(false),
		running: fluidui.NewProperty(""), some: fluidui.NewProperty(false),
	}
}

func (l *statusLine) element() fluidui.Element {
	copy := fluidui.Button("").Icon("copy").ID("chat-id-copy").AccessibleName("Copy the chat id").
		WithTooltip("Copy the chat id, and paste it to an agent to give it the context of this chat").
		Variant(fluidui.Ghost).Small().NoShrink().OnClick(l.copyID)
	return fluidui.FlexRow(
		fluidui.Text("").BindText(l.id).ID("chat-id").FontSize(13).Weight(600).NoShrink().Truncate(),
		copy,
		fluidui.Button("Waiting for you").Icon("message-circle-question").ID("status-waiting").Tone(fluidui.ToneWarning).
			Small().NoShrink().OnClick(l.c.showRequest).BindVisible(l.waiting),
		fluidui.Button("").BindText(l.running).Icon("terminal").ID("status-running").WithTooltip("Show what runs in the background").
			Variant(fluidui.Ghost).Small().NoShrink().OnClick(l.c.w.showProcess).BindVisible(l.some),
	).ID("status-line").Wrap().Grow(1).Basis(fluidui.Px(0)).Gap(8).Align(fluidui.AlignCenter)
}

// copyID puts the chat id on the clipboard.
func (l *statusLine) copyID() {
	l.c.w.copy(l.c.session.ID())
}

// draw shows the present status. The elements must be in the window.
func (l *statusLine) draw() {
	l.id.Set(l.c.session.ID())
	l.waiting.Set(l.c.chat.Status().Waiting)
	live := len(l.c.session.LiveProcesses())
	l.running.Set(fmt.Sprintf("%d running", live))
	l.some.Set(live > 0)
	use := state.InUse(l.c.chat.Status(), l.c.session.Connection(), l.c.connecting)
	l.c.picker.draw(use)
	l.c.context.draw(l.c.chat.Status().Usage)
	l.c.w.models.using.Set(use.Sentence())
}
