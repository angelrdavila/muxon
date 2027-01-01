package testutil

import (
	"errors"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// RunWithTempHome runs the tests of a package with MUXON_HOME set to a temp
// directory, so that no test writes to the developer's muxon home, and without the
// developer's MUXON_VERIFY_CMD. Call it from TestMain. Tests that share this home can be
// parallel; one that needs a home of its own sets MUXON_HOME again. Go programs that the
// tests compile are [WithoutPaths].
func RunWithTempHome(m *testing.M) { os.Exit(runWithTempHome(m)) }

func runWithTempHome(m *testing.M) int {
	home, err := os.MkdirTemp("", "muxon-test-home-")
	if err == nil {
		err = os.Setenv("MUXON_HOME", home)
	}
	if err == nil {
		err = errors.Join(os.Unsetenv("MUXON_VERIFY_CMD"), withoutProviders(home))
	}
	if err == nil {
		err = WithoutPaths()
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "set up the tests:", err)
		return 1
	}
	limitParallel()
	code := m.Run()
	if err := shortenTestLog(); err != nil {
		fmt.Fprintln(os.Stderr, "shorten the test log:", err)
	}
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove temp muxon home:", err)
	}
	return code
}

// mostParallel is how many tests of a package run at the same time, unless -parallel says
// so. Most of them wait for programs, and a system that is asked to start many at once
// starts fewer per second. Packages run at the same time too.
const mostParallel = 8

func limitParallel() {
	flag.Parse()
	given := false
	flag.Visit(func(f *flag.Flag) { given = given || f.Name == "test.parallel" })
	if !given && runtime.GOMAXPROCS(0) > mostParallel {
		_ = flag.Set("test.parallel", fmt.Sprint(mostParallel))
	}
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

// withoutProviders hides the keys of the developer and the public catalog of models, so that no
// test asks a real server.
func withoutProviders(home string) error {
	err := errors.Join(
		os.Setenv("MUXON_MODEL_CATALOG", "off"),
		os.Setenv("MUXON_OPENCODE_AUTH", filepath.Join(home, "no-auth.json")),
	)
	for _, entry := range os.Environ() {
		if name, _, _ := strings.Cut(entry, "="); strings.HasSuffix(name, "_API_KEY") {
			err = errors.Join(err, os.Unsetenv(name))
		}
	}
	return err
}
