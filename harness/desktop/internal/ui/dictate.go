package ui

import (
	"context"
	"errors"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// dictation writes what the user says into the prompt. The window has one for all chats,
// because there is one microphone. Its fields belong to the UI thread.
type dictation struct {
	w *Window
	*app.Dictation
	// on is the chat that the user speaks to, while muxon listens or writes.
	on *chatView
	// stop ends the work that runs, or is nil.
	stop context.CancelFunc

	idle, listening, busy *fluidui.Property[bool]
	note                  *fluidui.Property[string]
}

func newDictation(w *Window) *dictation {
	return &dictation{
		w: w, Dictation: app.NewDictation(app.DictationOptions{}), note: fluidui.NewProperty(""),
		idle: fluidui.NewProperty(true), listening: fluidui.NewProperty(false), busy: fluidui.NewProperty(false),
	}
}

// elements are the buttons beside the prompt of c, and what muxon does for them.
func (d *dictation) elements(c *chatView) []fluidui.Element {
	button := func(id, icon, name string, do func()) fluidui.Element {
		return fluidui.Button("").Icon(icon).ID(id).AccessibleName(name).WithTooltip(name).Variant(fluidui.Ghost).Small().OnClick(do)
	}
	return []fluidui.Element{
		button("dictate", "mic", "Speak instead of typing. What you say stays on this computer", func() { d.begin(c) }).BindVisible(d.idle),
		button("dictate-finish", "check", "Write down what you said", d.finish).BindVisible(d.listening),
		button("dictate-cancel", "x", "Stop the dictation", d.cancel).BindVisible(d.busy),
		fluidui.Text("").BindText(d.note).ID("dictate-note").FontSize(13).Muted().BindVisible(d.busy),
	}
}

// show says what muxon does now. An empty note means nothing.
func (d *dictation) show(note string, listening bool) {
	d.note.Set(note)
	d.idle.Set(note == "")
	d.busy.Set(note != "")
	d.listening.Set(listening)
	if note != "" {
		d.w.ui.AnnounceAccessibility(note, false)
	}
}

func (d *dictation) begin(c *chatView) {
	if !d.idle.Get() {
		return
	}
	ended, err := d.Begin()
	if errors.Is(err, app.ErrNoSpeechModel) {
		d.offer()
		return
	}
	if err != nil {
		d.w.report("Dictate", err)
		return
	}
	d.on = c
	ctx, cancel := context.WithCancel(d.w.ctx)
	d.stop = cancel
	d.show("Listening…", true)
	c.focus()
	go func() {
		select {
		case <-ended:
			d.w.ui.Post(func() {
				if ctx.Err() == nil && d.listening.Get() {
					d.finish()
				}
			})
		case <-ctx.Done():
		}
	}()
}

// finish writes down what the user said. If they went to another session meanwhile, the text
// waits in the prompt of this one.
func (d *dictation) finish() {
	if !d.listening.Get() {
		return
	}
	d.stop()
	c := d.on
	d.work("Writing down what you said…", func(ctx context.Context) error {
		said, err := d.Finish(ctx)
		if err == nil {
			d.w.ui.Post(func() {
				if view := c.view(); view != nil {
					view.prompt.SetValue(app.AddSaid(view.prompt.Value(), said))
					view.focus()
					return
				}
				c.draft = app.AddSaid(c.draft, said)
			})
		}
		return err
	})
}

// work does something away from the UI thread, one at a time.
func (d *dictation) work(note string, do func(context.Context) error) {
	ctx, cancel := context.WithCancel(d.w.ctx)
	d.stop = cancel
	d.show(note, false)
	d.w.closing.Go(func() {
		err := do(ctx)
		stopped := ctx.Err() != nil
		cancel()
		d.w.ui.Post(func() {
			d.on, d.stop = nil, nil
			d.show("", false)
			if !stopped {
				d.w.report("Dictate", err)
			}
		})
	})
}

func (d *dictation) offer() {
	var text string
	d.work("Looking for the speech model…", func(ctx context.Context) error {
		var err error
		if text, err = d.Offer(ctx); err == nil {
			d.w.ui.Post(func() {
				d.w.ask("Download the speech model?", text, choice{label: "Not now"},
					choice{label: "Download", variant: fluidui.Default, do: d.setUp})
			})
		}
		return err
	})
}

func (d *dictation) setUp() {
	if !d.idle.Get() {
		return
	}
	d.work("Getting the speech model…", func(ctx context.Context) error {
		err := d.SetUp(ctx, func(text string) {
			d.w.ui.Post(func() {
				if ctx.Err() == nil {
					d.note.Set(text)
				}
			})
		})
		if err == nil {
			d.w.ui.Post(func() { d.w.ui.AnnounceAccessibility("Dictation is ready", false) })
		}
		return err
	})
}

// cancel stops what muxon does, and forgets what the user said.
func (d *dictation) cancel() {
	if d.stop == nil {
		return
	}
	d.stop()
	if d.listening.Get() {
		d.Cancel()
		d.on, d.stop = nil, nil
		d.show("", false)
	}
}

// leave stops listening when the user leaves c.
func (d *dictation) leave(c *chatView) {
	if d.on == c && d.listening.Get() {
		d.cancel()
	}
}

// hold reports whether a goal of c has to wait for what the user says. It ends the recording.
func (d *dictation) hold(c *chatView) bool {
	if d.on == nil || d.on.liveSession != c.liveSession {
		return false
	}
	if d.listening.Get() {
		d.finish()
	} else {
		d.w.report("Send", errors.New("what you said is not written down yet. Send again in a moment"))
	}
	return true
}
