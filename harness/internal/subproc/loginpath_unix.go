//go:build unix

package subproc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// AdoptLoginPath sets PATH to what the user's login shell has. An app that was not
// started from a terminal often gets a shorter one and then can't find the user's
// programs. PATH stays as it is when the shell fails or ctx ends first.
func AdoptLoginPath(ctx context.Context) error {
	shell := os.Getenv("SHELL")
	if shell == "" {
		return errors.New("SHELL is not set")
	}
	const mark = "muxon-login-path"
	var out bytes.Buffer
	cmd := Command(ctx, shell, "-l", "-i", "-c", "echo "+mark+"; printenv PATH; echo "+mark)
	setProcessGroup(cmd)
	cmd.Cancel = func() error { return killProcessTree(cmd.Process) }
	cmd.WaitDelay = waitDelay
	cmd.Stdout = &out
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("read PATH from %s: %w", shell, errors.Join(ctx.Err(), err))
	}
	parts := strings.Split(out.String(), mark+"\n")
	if len(parts) < 3 || strings.TrimSpace(parts[1]) == "" {
		return fmt.Errorf("read PATH from %s: unexpected output", shell)
	}
	dirs := filepath.SplitList(strings.TrimSpace(parts[1]))
	for _, dir := range filepath.SplitList(os.Getenv("PATH")) {
		if !slices.Contains(dirs, dir) {
			dirs = append(dirs, dir)
		}
	}
	return os.Setenv("PATH", strings.Join(dirs, string(filepath.ListSeparator)))
}
