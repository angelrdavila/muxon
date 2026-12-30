package app

import (
	"context"
	"os"
	"os/signal"
	"syscall"
)

// UntilQuit returns a context that is done when the system asks muxon to end: at Ctrl+C,
// when the user logs out or when the terminal that muxon runs in closes. muxon then has
// the time to stop what it started.
func UntilQuit(ctx context.Context) (context.Context, context.CancelFunc) {
	signals := []os.Signal{os.Interrupt, syscall.SIGTERM}
	if !signal.Ignored(syscall.SIGHUP) {
		signals = append(signals, syscall.SIGHUP)
	}
	return signal.NotifyContext(ctx, signals...)
}
