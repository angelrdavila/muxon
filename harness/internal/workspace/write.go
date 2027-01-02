package workspace

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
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
	// paths are the changed files, and unknown is set when there are others.
	paths   map[string]bool
	unknown bool
	// mockups has the revision of the last change to each mock-up.
	mockups map[string]int
}

func newChangeTracker() *changeTracker {
	return &changeTracker{
		seen:   make(map[string][]byte),
		ranges: make(map[string]readRange),
		paths:  make(map[string]bool),

		mockups: make(map[string]int),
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
	w.track.changed = w.track.changed || len(paths) == 0
	w.track.unknown = w.track.unknown || len(paths) == 0
	for _, p := range paths {
		if mockup.Contains(w.root, p) {
			w.track.mockups[mockup.Name(p)] = w.track.revision
		} else {
			w.track.changed = true
			w.track.paths[p] = true
		}
	}
}

// ChangedPaths returns the files that changed since Open, as paths from the root with
// slashes, without mock-ups. complete is false when there may be others.
func (w *Workspace) ChangedPaths() (paths []string, complete bool) {
	for p := range w.track.paths {
		if filepath.IsAbs(p) {
			rel, err := filepath.Rel(w.root, p)
			if err != nil {
				continue
			}
			p = rel
		}
		if p = filepath.Clean(p); filepath.IsLocal(p) {
			paths = append(paths, filepath.ToSlash(p))
		}
	}
	slices.Sort(paths)
	return slices.Compact(paths), !w.track.unknown
}

// ChangedMockups returns the names of the mock-ups that changed since Open and still exist,
// each with the [Workspace.Revision] of its last change.
func (w *Workspace) ChangedMockups() map[string]int {
	changed := map[string]int{}
	for name, revision := range w.track.mockups {
		if _, err := os.Stat(filepath.Join(w.root, filepath.FromSlash(mockup.Dir), name)); err == nil {
			changed[name] = revision
		}
	}
	return changed
}

// ReadFile reads a workspace-relative file.
func (w *Workspace) ReadFile(rel string) ([]byte, error) {
	abs, err := w.Resolve(rel)
	if err != nil {
		return nil, err
	}
	return os.ReadFile(abs)
}

// Seen reports whether the file was read or written here.
func (w *Workspace) Seen(rel string) bool {
	_, ok := w.track.seen[rel]
	return ok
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
