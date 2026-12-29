package workspace

import (
	"fmt"
	"io/fs"
	"path/filepath"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

// Files maps each workspace file to a stamp of its size and modification time.
// Two calls show what a command changed. Ignored files, installed packages, and
// the .git and .muxon directories are left out.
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
			if rel == ".muxon" || ignored.SkipDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if ignored.SkipInSearchList(rel) {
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
