//go:build unix

package testutil

import (
	"os/exec"
	"path/filepath"
	"testing"
)

// TestWriteExecutable writes and starts programs in several tests at once, which fails now and
// then if the writing and the starting overlap.
func TestWriteExecutable(t *testing.T) {
	for range 8 {
		t.Run("", func(t *testing.T) {
			t.Parallel()
			for range 50 {
				path := filepath.Join(t.TempDir(), "run.sh")
				WriteExecutable(t, path, "#!/bin/sh\nexit 0\n")
				if err := exec.Command(path).Run(); err != nil {
					t.Fatal(err)
				}
			}
		})
	}
}
