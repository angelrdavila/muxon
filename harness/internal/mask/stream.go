package mask

import (
	"io"
	"sync"
)

// Stream masks text that comes in pieces. It keeps the end of a piece back while that can be the
// start of a value. The zero value is ready.
type Stream struct{ held string }

// Next returns what is safe to show after another piece.
func (s *Stream) Next(piece string) string {
	now := tables.Load()
	if now == nil {
		return piece
	}
	masked, held := now.scan(s.held+piece, false)
	s.held = held
	return masked
}

// End returns the rest, and starts over.
func (s *Stream) End() string {
	rest := Text(s.held)
	s.held = ""
	return rest
}

// Writer masks what is written to another writer. It is safe for concurrent use.
type Writer struct {
	mu     sync.Mutex
	stream Stream
	to     io.Writer
}

// NewWriter returns a Writer. The caller must call [Writer.End].
func NewWriter(to io.Writer) *Writer { return &Writer{to: to} }

// Write implements [io.Writer].
func (w *Writer) Write(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	return len(p), w.pass(w.stream.Next(string(p)))
}

// End writes what was kept back.
func (w *Writer) End() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.pass(w.stream.End())
}

func (w *Writer) pass(text string) error {
	if text == "" {
		return nil
	}
	_, err := io.WriteString(w.to, text)
	return err
}

// Log masks each write on its own, for a log that writes one entry at a time.
type Log struct{ To io.Writer }

// Write implements [io.Writer].
func (l Log) Write(p []byte) (int, error) {
	if _, err := io.WriteString(l.To, Text(string(p))); err != nil {
		return 0, err
	}
	return len(p), nil
}
