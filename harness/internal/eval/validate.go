package eval

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
)

// ValidationOptions controls deterministic task admission checks.
type ValidationOptions struct {
	Repeat        int
	GraderTimeout int
}

// ValidateTask verifies one task's declared admission controls.
func ValidateTask(ctx context.Context, prepared PreparedTask, opt ValidationOptions) error {
	if opt.Repeat <= 0 {
		opt.Repeat = 3
	}
	expect := prepared.Task.Control.WithDefaults()
	verify := visibleControl(prepared, expect)
	if len(prepared.Task.Check.Cmd) == 0 {
		return fmt.Errorf("task %s: independent check is required", prepared.Task.ID)
	}
	if prepared.Task.Solution == "" {
		return fmt.Errorf("task %s: reference solution is required", prepared.Task.ID)
	}
	if _, err := resolveSolutionPath(prepared, prepared.Task.Solution); err != nil {
		return err
	}
	wrongPath := strings.TrimSuffix(prepared.Task.Solution, ".patch") + ".wrong.patch"
	if _, err := resolveSolutionPath(prepared, wrongPath); err != nil {
		return err
	}
	for run := 1; run <= opt.Repeat; run++ {
		if err := validateControl(ctx, prepared, "", expect.Base, run); err != nil {
			return fmt.Errorf("base control: %w", err)
		}
		if err := validateControl(ctx, prepared, "", expect.NoOp, run); err != nil {
			return fmt.Errorf("no-op control: %w", err)
		}
		if err := validateControl(ctx, prepared, prepared.Task.Solution, expect.Reference, run); err != nil {
			return fmt.Errorf("reference control: %w", err)
		}
		if err := validateControl(ctx, prepared, wrongPath, expect.Wrong, run); err != nil {
			return fmt.Errorf("wrong-answer control: %w", err)
		}
		if verify == nil {
			continue
		}
		if err := validateControl(ctx, *verify, "", expect.Base, run); err != nil {
			return fmt.Errorf("verify_cmd on the untouched fixture: %w", err)
		}
		if err := validateControl(ctx, *verify, prepared.Task.Solution, expect.Reference, run); err != nil {
			return fmt.Errorf("verify_cmd on the reference: %w", err)
		}
	}
	return nil
}

// visibleControl returns the task graded by the command that the agent sees,
// without the hidden files. It returns nil when the task has no such command or
// doesn't expect the untouched fixture to fail.
func visibleControl(prepared PreparedTask, expect ControlExpectation) *PreparedTask {
	if len(prepared.Task.VerifyCmd) == 0 || expect.Base != "fail" {
		return nil
	}
	prepared.Task.Check = Check{Cmd: prepared.Task.VerifyCmd}
	return &prepared
}

func validateControl(ctx context.Context, prepared PreparedTask, patch, expected string, run int) error {
	if expected == "" {
		return nil
	}
	work, err := prepareWorkspace(prepared.Task, TrialOptions{TaskDir: prepared.TaskDir})
	if err != nil {
		return err
	}
	defer func() { _ = os.RemoveAll(work) }()
	if patch != "" {
		path, err := resolveSolutionPath(prepared, patch)
		if err != nil {
			return err
		}
		cmd := exec.CommandContext(ctx, "git", "-C", work, "apply", "--whitespace=nowarn", path) //nolint:gosec // G204: fixed git arguments; path is contained in the eval root
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("apply %s: %w: %s", filepath.Base(path), err, output)
		}
	}
	_, code, err := runCheck(ctx, work, prepared.Task, prepared.TaskDir)
	if err != nil {
		return fmt.Errorf("grader: %w", err)
	}
	passed := code == 0
	switch expected {
	case "pass":
		if !passed {
			return fmt.Errorf("run %d: got fail, want pass", run)
		}
	case "fail":
		if passed {
			return fmt.Errorf("run %d: got pass, want fail", run)
		}
	default:
		return fmt.Errorf("unknown expectation %q", expected)
	}
	return nil
}

func resolveSolutionPath(prepared PreparedTask, name string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("task %s: empty solution path", prepared.Task.ID)
	}
	root, err := filepath.Abs(filepath.Dir(prepared.TaskDir))
	if err != nil {
		return "", err
	}
	path, err := filepath.Abs(filepath.Join(prepared.TaskDir, name))
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || strings.HasPrefix(rel, "..") {
		return "", fmt.Errorf("task %s: solution escapes eval root", prepared.Task.ID)
	}
	info, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("task %s: solution %s: %w", prepared.Task.ID, name, err)
	}
	if !info.Mode().IsRegular() {
		return "", fmt.Errorf("task %s: solution %s is not a file", prepared.Task.ID, name)
	}
	return path, nil
}
