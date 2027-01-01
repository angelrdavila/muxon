package observability

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

func TestATraceCanBeDeletedWhileItIsWritten(t *testing.T) {
	folder := filepath.Join(t.TempDir(), "session")
	if err := os.Mkdir(folder, 0o700); err != nil {
		t.Fatal(err)
	}
	w, err := NewWriter(filepath.Join(folder, "trace.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := w.Close(); err != nil {
			t.Errorf("Close() = %v", err)
		}
	}()
	if err := w.Append(Event{Type: "zorp"}); err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(folder); err != nil {
		t.Errorf("RemoveAll() = %v while the trace is open", err)
	}
	if _, err := os.Stat(folder); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("Stat() = %v, want the folder gone", err)
	}
	if err := w.Append(Event{Type: "zorp"}); err != nil {
		t.Errorf("Append() = %v after the trace was deleted", err)
	}
}
