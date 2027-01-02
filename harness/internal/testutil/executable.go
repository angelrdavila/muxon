package testutil

import (
	"os"
	"syscall"
	"testing"
)

// WriteExecutable writes a file that the test can run right away. A program that another test
// starts meanwhile would get the open file too, and the system refuses to run a file while
// somebody can write to it. So nothing starts until the file is closed.
func WriteExecutable(t testing.TB, path, content string) {
	t.Helper()
	syscall.ForkLock.RLock()
	defer syscall.ForkLock.RUnlock()
	if err := os.WriteFile(path, []byte(content), 0o700); err != nil { //nolint:gosec // G306: a program has to be executable
		t.Fatal(err)
	}
}
