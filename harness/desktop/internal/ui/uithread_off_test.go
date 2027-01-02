//go:build !uithread

package ui

import (
	"os/exec"
	"testing"
)

func watchUIThread(*testing.T) (check func()) { return func() {} }

// TestDrivesThatDoNotAnswer runs the tests with that name again in a program that can let folders
// hang. The linker builds it only with a special flag.
func TestDrivesThatDoNotAnswer(t *testing.T) {
	t.Parallel()
	out, err := exec.CommandContext(t.Context(), "go", "test", "-tags=uithread", "-ldflags=-checklinkname=0", "-run=^TestDrive", ".").CombinedOutput()
	if err != nil {
		t.Errorf("%v\n%s", err, out)
	}
}
