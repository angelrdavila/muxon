package testutil

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// RunWithGitSettings is [RunWithTempHome] for tests of git itself. Git finds settings,
// its .gitconfig, in place of those of the user. Go programs that such tests start would
// also lose their caches on some systems, so other packages keep the user's settings.
func RunWithGitSettings(m *testing.M, settings string) {
	home, err := os.MkdirTemp("", "muxon-test-git-")
	if err == nil {
		err = os.WriteFile(filepath.Join(home, ".gitconfig"), []byte(settings), 0o600)
	}
	for _, name := range []string{"HOME", "XDG_CONFIG_HOME"} {
		if err == nil {
			err = os.Setenv(name, home)
		}
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, "set up the tests:", err)
		os.Exit(1)
	}
	code := runWithTempHome(m)
	if err := os.RemoveAll(home); err != nil {
		fmt.Fprintln(os.Stderr, "remove temp git settings:", err)
	}
	os.Exit(code)
}
