package testutil

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// FakeOpener replaces the program that opens files for the user. The new one runs the
// lines of a shell script, in which $1 is the file. It returns a function that says which
// file was opened last.
func FakeOpener(t *testing.T, script string) func() string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("needs a program that is a script")
	}
	dir := t.TempDir()
	last := filepath.Join(dir, "last")
	for _, name := range []string{"open", "xdg-open"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\nprintf %s \"$1\" > '"+last+"'\n"+script+"\n"), 0o700); err != nil { //nolint:gosec // G306: a program has to be executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return func() string {
		file, err := os.ReadFile(last) //nolint:gosec // G304: the test's own file
		if err != nil {
			return ""
		}
		return strings.TrimSpace(string(file))
	}
}
