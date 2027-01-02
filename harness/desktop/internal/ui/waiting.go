package ui

import (
	"context"
	"errors"
	"time"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// showWait is how long something takes before the window says that it waits for a folder.
const showWait = 400 * time.Millisecond

// waitNote says what waits for a folder, and lets the user cancel it. Its fields belong to the UI
// thread.
type waitNote struct {
	id     string
	text   *fluidui.Property[string]
	shown  *fluidui.Property[bool]
	cancel func()
}

func newWaitNote(id string) *waitNote {
	return &waitNote{id: id, text: fluidui.NewProperty(""), shown: fluidui.NewProperty(false)}
}

func (n *waitNote) element() fluidui.Element {
	return fluidui.FlexRow(
		fluidui.Text("").BindText(n.text).ID(n.id).FontSize(13).Muted().Grow(1).Basis(fluidui.Px(0)),
		fluidui.Button("Cancel").ID(n.id+"-cancel").Variant(fluidui.Outline).Small().NoShrink().OnClick(func() {
			if n.cancel != nil {
				n.cancel()
			}
		}),
	).NoShrink().Gap(8).Align(fluidui.AlignCenter).BindVisible(n.shown)
}

// show says text, or hides the note if that is empty.
func (n *waitNote) show(text string, cancel func()) {
	n.cancel = cancel
	n.text.Set(text)
	n.shown.Set(text != "")
}

// waiting is something that the user started in a session and that waits for its folder.
type waiting struct {
	text   string
	cancel context.CancelFunc
	// late is set after [showWait].
	late bool
}

// await does work for the session away from the UI thread, and then done on it. work must return
// when its context ends. text tells the user what waits. Only one thing waits at a time: await
// does nothing if there is one already, such as after a second click.
func (l *liveSession) await(text string, work func(context.Context) error, done func(error)) {
	if l.waiting != nil {
		return
	}
	ctx, cancel := context.WithCancel(l.w.ctx)
	now := &waiting{text: text, cancel: cancel}
	l.waiting = now
	late := time.AfterFunc(showWait, func() {
		l.w.ui.Post(func() {
			now.late = true
			l.showWaiting()
		})
	})
	l.w.closing.Go(func() {
		err := work(ctx)
		late.Stop()
		l.w.ui.Post(func() {
			cancel()
			l.waiting = nil
			l.showWaiting()
			if !l.over {
				done(err)
			}
			l.mark()
		})
	})
}

// showWaiting shows in the chat what waits for the folder.
func (l *liveSession) showWaiting() {
	view := l.view()
	switch {
	case view == nil:
	case l.waiting != nil && l.waiting.late:
		view.waits.show(l.waiting.text, l.waiting.cancel)
	default:
		view.waits.show("", nil)
	}
	l.mark()
}

// unlessEnded does work that can't be stopped, and returns early if ctx ends.
func unlessEnded(ctx context.Context, work func()) error {
	done := make(chan struct{})
	go func() {
		defer close(done)
		work()
	}()
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// submit sends a goal. Until it starts, the prompt box is free, and if it does not start, the user
// gets the text and the pictures back.
func (l *liveSession) submit(text string, pictures []attachment) {
	done := func(err error) {
		if err != nil {
			l.putBack(text, pictures)
		}
		l.sent("Send", err, typedGoal())
	}
	l.begin("Your goal waits for the project folder…", func(ctx context.Context) error {
		return l.session.SendPicturesContext(ctx, text, picturesOf(pictures))
	}, done)
}

// begin is [liveSession.await] for a goal. What does not depend on the folder refuses it at once.
func (l *liveSession) begin(text string, start func(context.Context) error, done func(error)) {
	if err := l.session.Ready(); err != nil && l.waiting == nil {
		done(err)
		return
	}
	l.await(text, start, done)
}

// writeDesign starts the goal of the [designAction].
func (l *liveSession) writeDesign() {
	l.begin("The design file waits for the project folder…", l.session.WriteDesignContext, func(err error) {
		if view := l.view(); err == nil && view != nil {
			view.focus()
		}
		l.sent("Write the design file", err, designGoal())
	})
}

// sent follows an attempt to start a goal. If that failed and the user can help, it asks, and
// start tries again. action names the attempt for an error message.
func (l *liveSession) sent(action string, err error, start goalStart) {
	view := l.view()
	switch {
	case errors.Is(err, context.Canceled):
	case err == nil && view != nil:
		view.toNewest()
	case view != nil && errors.Is(err, app.ErrUntrusted):
		l.w.askTrust(l.session, func() {
			if view := l.view(); view != nil {
				start.shown(view)
			}
		})
	case view != nil && l.w.offerWorktree(view, err, start):
	default:
		l.w.report(action, err)
	}
}

// putBack returns a goal that did not start to the prompt box, before what the user has typed
// there since.
func (l *liveSession) putBack(text string, pictures []attachment) {
	view := l.view()
	if view == nil {
		l.draft, l.pictures = before(text, l.draft), append(pictures, l.pictures...)
		return
	}
	view.prompt.SetValue(before(text, view.prompt.Value()))
	for _, picture := range pictures {
		view.attachments.show(picture.Attachment, picture.look)
	}
}

func before(text, rest string) string {
	if rest == "" {
		return text
	}
	return text + "\n" + rest
}
