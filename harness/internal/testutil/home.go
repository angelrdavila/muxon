package testutil

import (
	"fmt"
	"os"
	"testing"
)

// RunWithTempHome runs the tests of a package with MUXON_HOME set to a temp
// directory, so that no test writes to the developer's muxon home. Call it from
// TestMain.
func RunWithTempHome(m *testing.M) {
	home, err := os.MkdirTemp("", "muxon-test-home-")
	if err == nil {
		err = os.Setenv("MUXON_HOME", home)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "set temp muxon home:", err)
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove temp muxon home:", err)
	}
	os.Exit(code)
}
