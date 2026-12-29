package verifier

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

const (
	excerptLines = 50
	excerptBytes = 4096
)

// Result is a verify run outcome.
type Result struct {
	Command    []string
	ExitCode   int
	Passed     bool
	DurationMS int64
	// Excerpt is the end of the output.
	Excerpt string
	// Highlights are lines that look like failures from the output before Excerpt.
	Highlights []string
}

// Run executes argv directly (no shell).
func Run(ctx context.Context, workspaceRoot string, argv []string) (Result, error) {
	if len(argv) == 0 {
		return Result{}, errEmptyVerify
	}
	start := time.Now()
	out, exitCode, err := subproc.Run(ctx, workspaceRoot, argv, nil)
	dur := time.Since(start).Milliseconds()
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
