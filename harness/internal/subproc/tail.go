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
	return len(p), nil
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
