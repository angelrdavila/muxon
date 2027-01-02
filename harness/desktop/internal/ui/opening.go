package ui

import (
	"path/filepath"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// opening is a project or a session that is being opened.
type opening struct {
	// number is the one of [Window.opening] when the user last chose it. It is shown only if that
	// did not change since.
	number int
	// then are called at the end, and learn whether the session is on the screen.
	then []func(shown bool)
	// over is set once it is open or the user cancelled it, and late after [showWait].
	over, late bool
}

// startOpening notes that the user wants to open something. It returns nil if that is being opened
// already, so that two clicks don't open it twice. then may be nil.
func (w *Window) startOpening(to target, then func(shown bool)) *opening {
	w.opening++
	now, already := w.loading[to]
	if !already {
		now = &opening{}
		w.loading[to] = now
		time.AfterFunc(showWait, func() {
			w.ui.Post(func() {
				now.late = true
				w.showOpening()
			})
		})
	}
	now.number = w.opening
	if then != nil {
		now.then = append(now.then, then)
	}
	w.showOpening()
	if already {
		return nil
	}
	return now
}

// endOpening says that it is open, or that it won't be. It returns whether show, which may be nil,
// was called to put it on the screen: not if the user cancelled it or chose something else.
func (w *Window) endOpening(to target, now *opening, show func()) bool {
	if now.over {
		return false
	}
	now.over = true
	delete(w.loading, to)
	shown := show != nil && w.opening == now.number
	if shown {
		show()
	}
	w.showOpening()
	for _, then := range now.then {
		then(shown)
	}
	return shown
}

// showOpening says what is being opened if that takes long, and lets the user cancel it.
func (w *Window) showOpening() {
	for to, now := range w.loading {
		if now.late && now.number == w.opening {
			w.opens.show("Opening "+to.name()+"…", func() { w.endOpening(to, now, nil) })
			return
		}
	}
	w.opens.show("", nil)
}

func (to target) name() string {
	switch {
	case to.incognito:
		return "an incognito chat"
	case app.KnownNoProject(to.folder):
		return "a chat without a project"
	default:
		return filepath.Base(to.folder)
	}
}
