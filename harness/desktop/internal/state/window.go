package state

const (
	// page is how many rows are loaded at a time.
	page = 40
	// most is how many rows may stay loaded. Beyond that, scrolling gets slow.
	most = 100
)

// Window is the part of a chat that is loaded on the screen: its newest rows, and
// earlier ones when the user asks for them.
type Window struct {
	chat  *Chat
	first int
}

// NewWindow loads the newest rows of chat.
func NewWindow(chat *Chat) *Window {
	return &Window{chat: chat, first: max(0, len(chat.rows)-page)}
}

// Rows returns the loaded rows, oldest first.
func (w *Window) Rows() []*Row {
	return w.chat.rows[min(w.first, len(w.chat.rows)):]
}

// Hidden returns how many earlier rows are not loaded.
func (w *Window) Hidden() int { return w.first }

// Earlier loads more rows before the loaded ones and returns them.
func (w *Window) Earlier() []*Row {
	from := max(0, w.first-page)
	rows := w.chat.rows[from:w.first]
	w.first = from
	return rows
}

// Trim unloads all but the newest rows when there are too many, and reports whether
// it did. Call it only while the user looks at the newest rows.
func (w *Window) Trim() bool {
	if len(w.chat.rows)-w.first <= most {
		return false
	}
	w.first = len(w.chat.rows) - page
	return true
}
