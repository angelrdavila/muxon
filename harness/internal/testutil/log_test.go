package testutil

import (
	"bytes"
	"log"
	"log/slog"
	"strings"
	"testing"
)

func TestSetLog(t *testing.T) {
	var usual, captured bytes.Buffer
	before := log.Writer()
	log.SetOutput(&usual)
	t.Cleanup(func() { log.SetOutput(before) })
	t.Run("captured", func(t *testing.T) {
		SetLog(t, slog.NewTextHandler(&captured, nil))
		slog.Info("zorp")
	})
	slog.Info("quux")
	if !strings.Contains(captured.String(), "zorp") || strings.Contains(captured.String(), "quux") || !strings.Contains(usual.String(), "quux") {
		t.Errorf("the test captured %q, and the log has %q", captured.String(), usual.String())
	}
}
