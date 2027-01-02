package testutil

import (
	"log"
	"log/slog"
	"testing"
)

// SetLog sends the log to handler until the test ends. [slog.SetDefault] also redirects package
// log, which the handler at the start of a program writes to, so setting that one again is not
// enough to see what the next tests log.
func SetLog(t *testing.T, handler slog.Handler) {
	t.Helper()
	before, output, flags := slog.Default(), log.Writer(), log.Flags()
	slog.SetDefault(slog.New(handler))
	t.Cleanup(func() {
		slog.SetDefault(before)
		log.SetOutput(output)
		log.SetFlags(flags)
	})
}
