package subproc

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"slices"
	"strings"
	"time"
)

// Options configures one subprocess.
type Options struct {
	Dir string
	// ScrubKeys names environment variables to remove, on top of the built-in patterns.
	ScrubKeys []string
	// Env adds KEY=value entries after scrubbing.
	Env []string
	// Output receives stdout and stderr.
	Output io.Writer
	// Files are open files that the program gets as well. On Unix they are its
	// descriptors 3, 4 and so on. On Windows they keep the handles they have here, which
	// the program has to be told.
	Files []*os.File
}

// Run executes argv directly with env scrubbing and process-group timeout.
func Run(ctx context.Context, dir string, argv []string, scrubKeys []string) (stdout []byte, exitCode int, err error) {
	var buf bytes.Buffer
	code, err := RunTo(ctx, argv, Options{Dir: dir, ScrubKeys: scrubKeys, Output: &buf})
	if err != nil && code == 0 {
		return nil, 0, err
	}
	return buf.Bytes(), code, err
}

// RunTo is Run with the output sent to opt.Output. The exit code is -1 when ctx
// ended the process, and 0 with an error when the process could not start.
func RunTo(ctx context.Context, argv []string, opt Options) (int, error) {
	cmd, err := groupCommand(ctx, argv, opt)
	if err != nil {
		return 0, err
	}
	runErr := cmd.Run()
	if ctx.Err() != nil {
		return -1, ctx.Err()
	}
	if runErr == nil {
		return 0, nil
	}
	var exitErr *exec.ExitError
	if errors.As(runErr, &exitErr) {
		return exitErr.ExitCode(), nil
	}
	if errors.Is(runErr, exec.ErrWaitDelay) {
		return cmd.ProcessState.ExitCode(), nil
	}
	return 0, runErr
}

// groupCommand prepares argv to run in a process group of its own, with a scrubbed
// environment. The whole group is killed when ctx ends.
func groupCommand(ctx context.Context, argv []string, opt Options) (*exec.Cmd, error) {
	if err := validateArgv(argv); err != nil {
		return nil, err
	}
	cmd := Command(ctx, argv[0], argv[1:]...)
	cmd.Dir = opt.Dir
	cmd.Env = append(scrubEnv(os.Environ(), opt.ScrubKeys), opt.Env...)
	setProcessGroup(cmd)
	passFiles(cmd, opt.Files)
	cmd.Cancel = func() error { return killProcessTree(cmd.Process) }
	cmd.WaitDelay = waitDelay
	cmd.Stdout = opt.Output
	cmd.Stderr = opt.Output
	return cmd, nil
}

// waitDelay bounds the wait for output pipes after the program ended or was killed.
const waitDelay = time.Second

func validateArgv(argv []string) error {
	if len(argv) == 0 {
		return fmt.Errorf("empty argv")
	}
	base := strings.ToLower(filepathBase(argv[0]))
	shells := map[string]bool{"sh": true, "bash": true, "zsh": true, "cmd": true, "powershell": true}
	if shells[base] {
		for _, a := range argv[1:] {
			if a == "-c" {
				return fmt.Errorf("shell -c invocations are denied")
			}
		}
	}
	return nil
}

func filepathBase(p string) string {
	p = strings.ReplaceAll(p, "\\", "/")
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[i+1:]
	}
	return p
}

func scrubEnv(env []string, extraKeys []string) []string {
	keySet := make(map[string]bool)
	for _, k := range extraKeys {
		if k != "" {
			keySet[k] = true
		}
	}
	out := make([]string, 0, len(env))
	for _, e := range env {
		parts := strings.SplitN(e, "=", 2)
		if len(parts) < 1 {
			continue
		}
		key := parts[0]
		if keySet[key] {
			continue
		}
		upper := strings.ToUpper(key)
		if strings.HasSuffix(upper, "_API_KEY") || strings.HasSuffix(upper, "_TOKEN") || strings.HasSuffix(upper, "_SECRET") || strings.HasPrefix(upper, "AWS_") {
			continue
		}
		out = append(out, e)
	}
	return out
}

// WithoutGit drops git's own variables from env. They are set when muxon runs in a git
// hook, and would lead a git command to another repository.
func WithoutGit(env []string) []string {
	return slices.DeleteFunc(env, func(v string) bool { return strings.HasPrefix(strings.ToUpper(v), "GIT_") })
}

// RunWithTimeout runs argv with a deadline.
func RunWithTimeout(dir string, argv []string, scrubKeys []string, timeout time.Duration) ([]byte, int, error) {
	ctx, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	return Run(ctx, dir, argv, scrubKeys)
}
