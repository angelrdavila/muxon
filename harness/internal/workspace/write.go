package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/PLACEHOLDER/muxon/harness/internal/mockup"
)

type readRange struct {
	startLine int
	endLine   int
}

type changeTracker struct {
	seen     map[string][]byte
	ranges   map[string]readRange
	revision int
	changed  bool
}

func newChangeTracker() *changeTracker {
	return &changeTracker{
		seen:   make(map[string][]byte),
		ranges: make(map[string]readRange),
	}
}

func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ReadHash returns a content hash for a resolved absolute path.
func (w *Workspace) ReadHash(abs string) (string, error) {
	b, err := os.ReadFile(abs)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// NoteRead records content at read time for stale detection.
func (w *Workspace) NoteRead(rel string, content []byte) {
	w.NoteReadRange(rel, content, 0, 0)
}

// NoteReadRange records content and the line range the model last read.
func (w *Workspace) NoteReadRange(rel string, content []byte, startLine, endLine int) {
	w.track.seen[rel] = append([]byte(nil), content...)
	w.track.ranges[rel] = readRange{startLine: startLine, endLine: endLine}
}

// WriteFile atomically writes data to a workspace-relative path. The model knows
// what it wrote, so the new content counts as seen and a second edit is not stale.
func (w *Workspace) WriteFile(rel string, data []byte) error {
	abs, err := w.Resolve(rel)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	dir := filepath.Dir(abs)
	tmp, err := os.CreateTemp(dir, ".muxon-write-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	if err := os.Rename(tmpName, abs); err != nil {
		os.Remove(tmpName)
		return err
	}
	w.track.seen[rel] = append([]byte(nil), data...)
	w.NoteMutation(rel)
	if mockup.Contains(w.root, rel) {
		if err := mockup.KeepOutOfCommits(w.root); err != nil {
			slog.Warn("git may show the mock-ups as new files", "err", err)
		}
	}
	return nil
}

// Revision is how many times this workspace has been written or deleted.
func (w *Workspace) Revision() int {
	return w.track.revision
}

// NoteMutation records a successful write or delete of paths. Without paths it is not
// known what changed. See [Workspace.Changed].
func (w *Workspace) NoteMutation(paths ...string) {
	w.track.revision++
	if len(paths) == 0 || slices.ContainsFunc(paths, func(p string) bool { return !mockup.Contains(w.root, p) }) {
		w.track.changed = true
	}
}

// ReadFile reads a workspace-relative file.
func (w *Workspace) ReadFile(rel string) ([]byte, error) {
	abs, err := w.Resolve(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(abs)
}

// CheckFresh returns an error if the file changed since it was last read or written here.
func (w *Workspace) CheckFresh(rel string) error {
	abs, err := w.Resolve(rel)
	if err != nil {
		return err
	}
	cur, err := os.ReadFile(abs)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	seen, ok := w.track.seen[rel]
	if !ok {
		return nil
	}
	if !bytesEqual(seen, cur) {
		meta := w.track.ranges[rel]
		if meta.startLine > 0 && meta.endLine >= meta.startLine {
			return fmt.Errorf("file changed since you read it; re-read lines %d–%d", meta.startLine, meta.endLine)
		}
		return fmt.Errorf("file changed since you read it; re-read %s", rel)
	}
	return nil
}
