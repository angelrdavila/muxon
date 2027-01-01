package workspace

import (
	"fmt"
	"io/fs"
	"path/filepath"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

const ownDir = ".muxon"

// isOwn reports whether a path holds muxon's own data, and not a mock-up.
func isOwn(rel string) bool {
	return !mockup.Named(rel) && (rel == ownDir || strings.HasPrefix(rel, ownDir+"/"))
}

// Files maps each workspace file to a stamp of its size and modification time.
// Two calls show what a command changed. Ignored files, installed packages, and
// the .git and .muxon directories are left out, except for the mock-ups in .muxon.
func (w *Workspace) Files() (map[string]string, error) {
	ignored, err := security.LoadIgnore(w.root, nil)
	if err != nil {
		return nil, err
	}
	files := make(map[string]string)
	err = filepath.WalkDir(w.root, func(name string, entry fs.DirEntry, err error) error {
		if err != nil {
			if name == w.root {
				return err
			}
			return nil
		}
		rel, err := filepath.Rel(w.root, name)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if entry.IsDir() {
			if rel != ownDir && (isOwn(rel) || ignored.SkipDir(rel)) {
				return filepath.SkipDir
			}
			return nil
		}
		if isOwn(rel) || ignored.SkipInSearchList(rel) {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return nil
		}
		files[rel] = fmt.Sprintf("%d %d", info.Size(), info.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return nil, fmt.Errorf("list workspace files: %w", err)
	}
	return files, nil
}
