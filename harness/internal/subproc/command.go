package subproc

import (
	"context"
	"os/exec"
)

// Command is [exec.CommandContext] for programs that muxon starts for itself. All of
// muxon starts programs through this package, because on Windows a console program
// opens a window of its own when muxon has no console, as in the desktop app.
func Command(ctx context.Context, name string, args ...string) *exec.Cmd {
	cmd := exec.CommandContext(ctx, name, args...) //nolint:gosec // G204: the callers choose the program
	hideWindow(cmd)
	return cmd
}
