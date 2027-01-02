package observability

import (
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// Writer appends JSONL events.
type Writer struct {
	mu  sync.Mutex
	out io.Writer
}

// NewWriter creates a trace writer targeting a file path. The file can be deleted while the
// writer is open, because the user can delete a session that runs a goal. On Windows that
// takes an [os.Root]: what [os.OpenFile] has open can't be deleted there.
func NewWriter(path string) (*Writer, error) {
	folder, err := os.OpenRoot(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	defer func() { _ = folder.Close() }()
	f, err := folder.OpenFile(filepath.Base(path), os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o600)
	if err != nil {
		return nil, err
	}
	return &Writer{out: f}, nil
}

// NewWriterIO wraps an io.Writer (tests).
func NewWriterIO(w io.Writer) *Writer {
	return &Writer{out: w}
}

// Append writes one event as a JSON line, without the values of the user's secrets.
func (w *Writer) Append(ev Event) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	b, err := json.Marshal(ev)
	if err != nil {
		return err
	}
	if _, err := w.out.Write(mask.JSON(b)); err != nil {
		return err
	}
	if _, err := w.out.Write([]byte{'\n'}); err != nil {
		return err
	}
	return nil
}

// RecordCall appends one terminal provider attempt.
func (w *Writer) RecordCall(record provider.CallRecord) error {
	return w.Append(CallRecordEvent(record))
}

// Close closes the underlying file when it is an *os.File.
func (w *Writer) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	if f, ok := w.out.(*os.File); ok {
		return f.Close()
	}
	return nil
}
