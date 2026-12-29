package verifier

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"
)

// TestHangingCheck is the check that TestRunTimeout runs.
func TestHangingCheck(t *testing.T) {
	if os.Getenv("MUXON_TEST_HANG") == "" {
		t.Skip("only runs as a subprocess")
	}
	_, _ = os.Stdout.WriteString("waiting for the zorp\n")
	time.Sleep(time.Minute)
}

func TestRunTimeout(t *testing.T) {
	t.Setenv("MUXON_TEST_HANG", "1")
	argv := []string{os.Args[0], "-test.run=^TestHangingCheck$", "-test.v"}
	started := time.Now()
	res, err := Run(context.Background(), t.TempDir(), argv, 2*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if took := time.Since(started); took > 20*time.Second {
		t.Errorf("took %v after a 2s timeout", took)
	}
	if res.Passed || !res.TimedOut {
		t.Errorf("result = %+v, want a timeout", res)
	}
	text := FormatVerifyFailure(res)
	if !strings.Contains(text, "within 2s") || !strings.Contains(text, "waiting for the zorp") {
		t.Errorf("failure text = %q", text)
	}
	var baseline BaselineCache
	baseline.StartBaseline(context.Background(), t.TempDir(), argv, time.Second, true)
	if !baseline.TimedOut() || !strings.Contains(baseline.Note(), "did not finish") {
		t.Errorf("baseline note = %q", baseline.Note())
	}
}

func TestRunReportsCancel(t *testing.T) {
	t.Setenv("MUXON_TEST_HANG", "1")
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if res, err := Run(ctx, t.TempDir(), []string{os.Args[0], "-test.run=^TestHangingCheck$"}, time.Minute); err == nil || res.TimedOut {
		t.Errorf("Run() = %+v, %v, want the caller's own deadline as an error", res, err)
	}
}
