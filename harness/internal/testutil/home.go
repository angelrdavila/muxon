package testutil

import (
	"fmt"
	"os"
	"os/exec"
	"strings"
	"testing"
)

// RunWithTempHome runs the tests of a package with MUXON_HOME set to a temp
// directory, so that no test writes to the developer's muxon home. Call it from
// TestMain. Go programs that the tests compile are [WithoutPaths].
func RunWithTempHome(m *testing.M) {
	home, err := os.MkdirTemp("", "muxon-test-home-")
	if err == nil {
		err = os.Setenv("MUXON_HOME", home)
	}
	if err == nil {
		err = WithoutPaths()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "set up the tests:", err)
		os.Exit(1)
	}
	code := m.Run()
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove temp muxon home:", err)
	}
	os.Exit(code)
}

// WithoutPaths makes Go leave the folder of the source out of the programs that it
// compiles from now on. The same source in another temp directory then gives the same
// program. A virus scanner that checks each new program knows it from the run before.
func WithoutPaths() error {
	const flag = "-trimpath"
	flags := os.Getenv("GOFLAGS")
	// A set GOFLAGS hides the flags that the user saved with go env -w.
	if out, err := exec.Command("go", "env", "GOFLAGS").Output(); err == nil {
		flags = strings.TrimSpace(string(out))
	}
	for _, have := range strings.Fields(flags) {
		if have == flag || strings.HasPrefix(have, flag+"=") {
			return nil
		}
	}
	return os.Setenv("GOFLAGS", strings.TrimSpace(flags+" "+flag))
}
