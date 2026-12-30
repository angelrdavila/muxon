package subproc

import (
	"context"
	"os"
	"os/exec"
	"time"
)

const (
	// politeWait is how long Stop waits for a process that was asked to end.
	politeWait = 2 * time.Second
	// stopWait bounds how long Stop waits for a killed process to be reaped.
	stopWait = 5 * time.Second
)

// Process is a command that keeps running after [Start] returns. The caller must
// call Stop. It is safe for concurrent use.
type Process struct {
	cmd  *exec.Cmd
	done chan struct{}
}

// Start runs argv in the background with the same rules as [Run]. When the command
// ends, the programs that it left behind are ended too, except on Windows and except
// those that detached themselves, as a service does.
func Start(argv []string, opt Options) (*Process, error) {
	if err := validateArgv(argv); err != nil {
		return nil, err
	}
	cmd := Command(context.Background(), argv[0], argv[1:]...)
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
		killLeftBehind(cmd.Process)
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

// Stop ends the process and its children: first politely, where the system has a way
// to, then by force. It does nothing after the process has exited.
func (p *Process) Stop() {
	if _, exited := p.Exited(); exited {
		return
	}
	if askToEnd(p.cmd.Process) && p.wait(politeWait) {
		return
	}
	_ = killProcessTree(p.cmd.Process) // It fails only when the process is already gone.
	p.wait(stopWait)
}

func (p *Process) wait(limit time.Duration) (exited bool) {
	select {
	case <-p.done:
		return true
	case <-time.After(limit):
		return false
	}
}
