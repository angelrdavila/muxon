package subproc

import (
	"bytes"
	"regexp"
	"strings"
	"sync"
)

var ansiEscape = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|[@-Z\\\\-_])")

// PlainText returns output without colors and other commands for a terminal, and with
// \n as the only line break.
func PlainText(output string) string {
	return strings.NewReplacer("\r\n", "\n", "\r", "\n").Replace(ansiEscape.ReplaceAllString(output, ""))
}

// Tail is a writer that keeps the last bytes written to it. It is safe for
// concurrent use, so output can be read while a process is still writing.
type Tail struct {
	mu    sync.Mutex
	limit int
	buf   []byte
	// written counts all bytes, also those that were dropped.
	written int64
}

// NewTail returns a Tail that keeps at most limit bytes.
func NewTail(limit int) *Tail {
	return &Tail{limit: limit}
}

// Write implements io.Writer. It never fails.
func (t *Tail) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.buf = append(t.buf, p...)
	t.written += int64(len(p))
	if over := len(t.buf) - t.limit; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
	}
	return len(p), nil
}

// From returns the kept output from a position on, and the position after it. The first
// position is 0. Output that was dropped is left out.
func (t *Tail) From(position int64) (output []byte, next int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	kept := int64(len(t.buf))
	from := min(max(position-(t.written-kept), 0), kept)
	return bytes.Clone(t.buf[from:]), t.written
}

// String returns the kept output, and says so when earlier output was dropped.
func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := strings.ToValidUTF8(string(t.buf), "")
	if t.written > int64(len(t.buf)) {
		return "...[earlier output dropped]\n" + text
	}
	return text
}
