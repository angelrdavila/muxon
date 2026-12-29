package subproc

import (
	"os"
	"os/exec"
	"time"
)

// stopWait bounds how long Stop waits for a killed process to be reaped.
const stopWait = 5 * time.Second

// Process is a command that keeps running after [Start] returns. The caller must
// call Stop.
type Process struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// Start runs argv in the background with the same rules as [Run].
func Start(argv []string, opt Options) (*Process, error) {
	if err := validateArgv(argv); err != nil {
		return nil, err
	}
	cmd := exec.Command(argv[0], argv[1:]...) //nolint:gosec // G204: running the caller's argv is the purpose
	cmd.Dir = opt.Dir
	cmd.Env = append(scrubEnv(os.Environ(), opt.ScrubKeys), opt.Env...)
	cmd.WaitDelay = waitDelay
	cmd.Stdout = opt.Output
	cmd.Stderr = opt.Output
	setProcessGroup(cmd)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		_ = cmd.Wait() // The exit code is read from ProcessState.
	}()
	return p, nil
}

// Done is closed when the process has exited.
func (p *Process) Done() <-chan struct{} {
	return p.done
}

// Exited reports whether the process has exited, and its exit code. The code is
// -1 when a signal ended the process.
func (p *Process) Exited() (code int, exited bool) {
	select {
	case <-p.done:
		return p.cmd.ProcessState.ExitCode(), true
	default:
		return 0, false
	}
}

// Stop kills the process and its children. It does nothing after the process
// has exited.
func (p *Process) Stop() {
	if _, exited := p.Exited(); exited {
		return
	}
	_ = killProcessTree(p.cmd.Process) // It fails only when the process is already gone.
	select {
	case <-p.done:
	case <-time.After(stopWait):
	}
}
