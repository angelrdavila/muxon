package state

import "slices"

const (
	// page is how many rows are loaded at first. If they don't fill the window, more are.
	page = 20
	// step is how many more rows are loaded at a time while the user scrolls. More take so long
	// that the window skips frames.
	step = 5
	// most is how many rows may stay loaded, if they are far from what the user sees. Each one
	// makes every frame slower, also while it is out of view.
	most = 30
)

// Window is the part of a chat that is loaded on the screen: its newest rows, or those
// around the place where the user reads.
type Window struct {
	chat *Chat
	// first is the first loaded row, and last the one after them. While newest is set, last
	// has no meaning, because every new row is loaded.
	first, last int
	newest      bool
}

// NewWindow loads the newest rows of chat.
func NewWindow(chat *Chat) *Window {
	return &Window{chat: chat, first: max(0, len(chat.rows)-page), newest: true}
}

func (w *Window) bounds() (first, last int) {
	last = len(w.chat.rows)
	if !w.newest {
		last = min(w.last, last)
	}
	return min(w.first, last), last
}

// Rows returns the loaded rows, oldest first.
func (w *Window) Rows() []*Row {
	first, last := w.bounds()
	return w.chat.rows[first:last]
}

// Hidden returns how many rows before and after the loaded ones are not loaded.
func (w *Window) Hidden() (before, after int) {
	first, last := w.bounds()
	return first, len(w.chat.rows) - last
}

// Newest reports whether the newest rows are loaded, and new ones will be.
func (w *Window) Newest() bool { return w.newest }

// Earlier loads more rows before the loaded ones and returns them.
func (w *Window) Earlier() []*Row {
	to, _ := w.bounds()
	w.first = max(0, to-step)
	return w.chat.rows[w.first:to]
}

// Later loads more rows after the loaded ones and returns them.
func (w *Window) Later() []*Row {
	_, from := w.bounds()
	w.last = min(from+step, len(w.chat.rows))
	w.newest = w.last == len(w.chat.rows)
	return w.chat.rows[from:w.last]
}

// Excess returns how many rows to unload, which is none while there are not too many.
func (w *Window) Excess() int { return max(0, len(w.Rows())-most) }

// Unload forgets that many of the oldest and of the newest loaded rows.
func (w *Window) Unload(oldest, newest int) {
	first, last := w.bounds()
	w.first = min(first+oldest, last)
	if newest > 0 {
		w.last, w.newest = max(last-newest, w.first), false
	}
}

// Hold stops loading new rows once there are too many, and keeps the shown ones. Call it
// while the user reads earlier rows. It reports whether it did.
func (w *Window) Hold(shown int) bool {
	more := len(w.Rows()) - max(shown, most)
	if !w.newest || more <= 0 {
		return false
	}
	w.Unload(0, more)
	return true
}

// Page is how many rows are loaded at first.
func (w *Window) Page() int { return page }

// Trim unloads all but the newest rows when there are too many, and reports whether
// it did. Call it only while the user looks at the newest rows.
func (w *Window) Trim() bool {
	if !w.newest || len(w.Rows()) <= most {
		return false
	}
	w.first = len(w.chat.rows) - page
	return true
}

// Reach loads row and those around it in place of the loaded ones, unless it is one of them.
// It reports whether it did.
func (w *Window) Reach(row *Row) bool {
	at := slices.Index(w.chat.rows, row)
	first, last := w.bounds()
	if at < 0 || at >= first && at < last {
		return false
	}
	w.first = max(0, min(at-page/2, len(w.chat.rows)-page))
	w.last = min(w.first+page, len(w.chat.rows))
	w.newest = w.last == len(w.chat.rows)
	return true
}

// ReachNewest is [Window.Reach] for the newest row.
func (w *Window) ReachNewest() bool {
	return len(w.chat.rows) > 0 && w.Reach(w.chat.rows[len(w.chat.rows)-1])
}
