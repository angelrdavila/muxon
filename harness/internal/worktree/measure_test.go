package worktree

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestMeasure(t *testing.T) {
	t.Parallel()
	folder := t.TempDir()
	written := time.Now().Add(-time.Hour).Truncate(time.Second)
	for name, age := range map[string]time.Duration{
		"a.zz": 0, "deep/er/b.zz": time.Hour, ".git/index": -time.Minute, "from the future": -24 * time.Hour, "inside/c.zz": -time.Minute,
		"other/inside/d.zz": time.Hour,
	} {
		write(t, folder, name, strings.Repeat("x", 100))
		at := written.Add(-age)
		must(t, os.Chtimes(filepath.Join(folder, filepath.FromSlash(name)), at, at))
	}
	got, err := Measure(t.Context(), folder, []string{filepath.Join(folder, "inside"), folder, filepath.Join(folder, "missing")})
	if err != nil || got.Bytes != 500 || !got.Changed.Equal(written) || got.Partial {
		t.Errorf("Measure() = %+v, %v, want 500 bytes, changed at %s", got, err, written)
	}
	if got, err := Measure(t.Context(), folder, nil); err != nil || got.Bytes != 600 {
		t.Errorf("with everything: %+v, %v", got, err)
	}
	if got, err := Measure(t.Context(), t.TempDir(), nil); err != nil || got != (Usage{}) {
		t.Errorf("of an empty folder: %+v, %v", got, err)
	}
	if _, err := Measure(t.Context(), filepath.Join(folder, "missing"), nil); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("of no folder: %v", err)
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := Measure(stopped, folder, nil); !errors.Is(err, context.Canceled) {
		t.Errorf("after a stop: %v", err)
	}
}

func TestMeasureDoesNotFollowLinks(t *testing.T) {
	t.Parallel()
	folder, other := t.TempDir(), t.TempDir()
	write(t, other, "large.zz", strings.Repeat("x", 5000))
	write(t, folder, "a.zz", "x")
	if err := os.Symlink(other, filepath.Join(folder, "link")); err != nil {
		t.Skip("this system can't make links:", err)
	}
	if got, err := Measure(t.Context(), folder, nil); err != nil || got.Bytes >= 5000 {
		t.Errorf("Measure() = %+v, %v", got, err)
	}
}
