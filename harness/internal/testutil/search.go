package testutil

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// FilesWith returns the files below root that have one of the words in them or in their path. A file that
// is deleted meanwhile has none. It waits for one that is locked, as SQLite does on Windows while it
// uses a database.
func FilesWith(t *testing.T, root string, words ...string) []string {
	t.Helper()
	var found []string
	files := os.DirFS(root)
	err := fs.WalkDir(files, ".", func(path string, entry fs.DirEntry, err error) error {
		if errors.Is(err, fs.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		text := path
		if !entry.IsDir() {
			content, err := fs.ReadFile(files, path)
			for end := time.Now().Add(10 * time.Second); err != nil && !errors.Is(err, fs.ErrNotExist) && time.Now().Before(end); {
				time.Sleep(10 * time.Millisecond)
				content, err = fs.ReadFile(files, path)
			}
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			if err != nil {
				return err
			}
			text += "\n" + string(content)
		}
		if slices.ContainsFunc(words, func(word string) bool { return strings.Contains(text, word) }) {
			found = append(found, filepath.Join(root, filepath.FromSlash(path)))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}
