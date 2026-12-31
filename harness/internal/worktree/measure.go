package worktree

import (
	"context"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// Usage is what the files of a folder take on the disk.
type Usage struct {
	// Bytes is the size of all files, also those that git ignores.
	Bytes int64
	// Changed is when a file was last written, without those of git itself. It is zero
	// when there is none.
	Changed time.Time
	// Partial is set when something in the folder could not be read, so that there may be more.
	Partial bool
}

// Measure adds up the files in folder. It does not follow links, and leaves out the folders in
// without, such as other worktrees that are inside this one.
func Measure(ctx context.Context, folder string, without []string) (Usage, error) {
	apart := map[string][]os.FileInfo{}
	for _, other := range without {
		if info, err := os.Stat(other); err == nil {
			name := strings.ToLower(filepath.Base(other))
			apart[name] = append(apart[name], info)
		}
	}
	var usage Usage
	now := time.Now()
	ofGit := filepath.Join(folder, ".git")
	err := filepath.WalkDir(folder, func(path string, entry fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == folder {
				return err
			}
			usage.Partial = true
			return nil
		}
		if entry.IsDir() {
			for _, other := range apart[strings.ToLower(entry.Name())] {
				if info, err := entry.Info(); path != folder && err == nil && os.SameFile(info, other) {
					return filepath.SkipDir
				}
			}
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			usage.Partial = true
			return nil
		}
		usage.Bytes += info.Size()
		if at := info.ModTime(); at.After(usage.Changed) && !at.After(now) && path != ofGit && !strings.HasPrefix(path, ofGit+string(filepath.Separator)) {
			usage.Changed = at
		}
		return nil
	})
	return usage, err
}
