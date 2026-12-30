package subproc

import (
	"strings"
	"sync"
)

// Tail is a writer that keeps the last bytes written to it. It is safe for
// concurrent use, so output can be read while a process is still writing.
type Tail struct {
	mu      sync.Mutex
	limit   int
	buf     []byte
	dropped bool
	written int64
	more    chan struct{}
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
	if over := len(t.buf) - t.limit; over > 0 {
		t.buf = append(t.buf[:0], t.buf[over:]...)
		t.dropped = true
	}
	t.written += int64(len(p))
	if t.more != nil {
		close(t.more)
		t.more = nil
	}
	return len(p), nil
}

// Written returns how many bytes were written so far, and a channel that is closed at the
// next write.
func (t *Tail) Written() (int64, <-chan struct{}) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.more == nil {
		t.more = make(chan struct{})
	}
	return t.written, t.more
}

// After returns a copy of the kept output that follows the first n bytes written, and the
// position where it starts. That is more than n when output was dropped.
func (t *Tail) After(n int64) (output []byte, start int64) {
	t.mu.Lock()
	defer t.mu.Unlock()
	start = min(max(n, t.written-int64(len(t.buf))), t.written)
	return append([]byte(nil), t.buf[int64(len(t.buf))-(t.written-start):]...), start
}

// String returns the kept output, and says so when earlier output was dropped.
func (t *Tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	text := strings.ToValidUTF8(string(t.buf), "")
	if t.dropped {
		return "...[earlier output dropped]\n" + text
	}
	return text
}
