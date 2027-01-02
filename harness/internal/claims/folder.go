package claims

import (
	"os"
	"path/filepath"

	"github.com/angelrdavila/muxon/harness/internal/chatdir"
)

// Overlap reports whether work in one of the folders can touch files of the other: they are
// the same folder, by whatever name, or one is inside the other. A folder that belongs to a
// git repository or worktree of its own does not overlap with what is around it, and neither
// does one of [chatdir].
func Overlap(a, b string) bool { return inside(a, b) || inside(b, a) }

// inside reports whether folder is outer or a part of it.
func inside(folder, outer string) bool {
	folder = resolve(folder)
	chat := chatdir.Of(folder)
	for at := folder; ; at = filepath.Dir(at) {
		if sameFolder(at, outer) {
			return true
		}
		if at == chat {
			return false
		}
		if _, err := os.Lstat(filepath.Join(at, ".git")); err == nil || at == filepath.Dir(at) {
			return false
		}
	}
}

// resolve returns the path without links, as far as that is known.
func resolve(folder string) string {
	if whole, err := filepath.Abs(folder); err == nil {
		folder = whole
	}
	if resolved, err := filepath.EvalSymlinks(folder); err == nil {
		return resolved
	}
	return folder
}

func sameFolder(a, b string) bool {
	if a == b {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}
