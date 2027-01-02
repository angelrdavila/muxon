package testutil

import (
	"os"
	"path/filepath"
	"testing"
)

// OtherName returns another path of a folder, whose path without links is not the same: its short
// name on Windows, if it has one, or else a link. It skips the test where neither is possible.
func OtherName(t testing.TB, folder string) string {
	t.Helper()
	if name := shortName(folder); name != "" {
		return name
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skipf("a folder has only one name here: %v", err)
	}
	return link
}
