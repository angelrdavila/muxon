//go:build unix

package files

import (
	"errors"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// TestPipes uses pipes that nobody writes to. Opening one would wait forever.
func TestPipes(t *testing.T) {
	t.Parallel()
	p, root := project(t, map[string]string{"sub/x": ""})
	for _, name := range []string{"pipe", ".gitignore", "sub/.gitignore"} {
		if err := syscall.Mkfifo(filepath.Join(root, name), 0o600); err != nil {
			t.Skipf("no pipes here: %v", err)
		}
	}
	done := make(chan error, 1)
	go func() {
		_, err := p.File("pipe")
		read(t, p, ".")
		read(t, p, "sub")
		done <- err
	}()
	select {
	case err := <-done:
		if !errors.Is(err, ErrSpecial) {
			t.Errorf("a pipe: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("reading waits for a pipe")
	}
}
