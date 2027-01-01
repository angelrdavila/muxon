package verifier

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// DefaultTimeout is how long one check may run when the config sets no timeout.
const DefaultTimeout = 10 * time.Minute

const (
	excerptLines = 50
	excerptBytes = 4096
)

// Result is a verify run outcome.
type Result struct {
	Command  []string
	ExitCode int
	Passed   bool
	// TimedOut means that the check was stopped after Timeout, before it finished.
	TimedOut   bool
	Timeout    time.Duration
	DurationMS int64
	// Excerpt is the end of the output.
	Excerpt string
	// Highlights are lines that look like failures from the output before Excerpt.
	Highlights []string
	output     string
}

// Run executes argv directly (no shell). A check that is still running after
// timeout is stopped and has not passed. A timeout of zero means [DefaultTimeout].
func Run(ctx context.Context, workspaceRoot string, argv []string, timeout time.Duration) (Result, error) {
	if len(argv) == 0 {
		return Result{}, errEmptyVerify
	}
	if timeout <= 0 {
		timeout = DefaultTimeout
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	start := time.Now()
	out, exitCode, err := subproc.Output(runCtx, argv, subproc.Options{Dir: workspaceRoot, Yield: true})
	dur := time.Since(start).Milliseconds()
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		excerpt, cut := excerptOutput(string(out), excerptLines)
		return Result{
			Command:    argv,
			ExitCode:   -1,
			TimedOut:   true,
			Timeout:    timeout,
			DurationMS: dur,
			Excerpt:    excerpt,
			Highlights: highlights(cut),
			output:     string(out),
		}, nil
	}
	if err != nil {
		return Result{}, err
	}
	if exitCode < 0 {
		return Result{}, fmt.Errorf("verify process ended without an exit code")
	}
	excerpt, cut := excerptOutput(string(out), excerptLines)
	return Result{
		Command:    argv,
		ExitCode:   exitCode,
		Passed:     exitCode == 0,
		DurationMS: dur,
		Excerpt:    excerpt,
		Highlights: highlights(cut),
		output:     string(out),
	}, nil
}

var errEmptyVerify = &verifyError{"empty verify command"}

type verifyError struct{ msg string }

func (e *verifyError) Error() string { return e.msg }

// excerptOutput returns the end of s and the lines before it.
func excerptOutput(s string, maxLines int) (string, []string) {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	start := max(0, len(lines)-maxLines)
	size := 0
	for i := len(lines) - 1; i >= start; i-- {
		size += len(lines[i]) + 1
		if size > excerptBytes+1 {
			start = i + 1
			break
		}
	}
	if start == len(lines) {
		last := lines[len(lines)-1]
		return strings.ToValidUTF8(last[len(last)-excerptBytes:], ""), lines[:len(lines)-1]
	}
	return strings.Join(lines[start:], "\n"), lines[:start]
}
