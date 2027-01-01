package subproc

import (
	"context"
	"errors"
	"fmt"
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
	cmd, err := groupCommand(context.Background(), argv, opt)
	if err != nil {
		return nil, err
	}
	if err := start(cmd, opt); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, done: make(chan struct{})}
	go func() {
		defer close(p.done)
		_ = cmd.Wait() // ProcessState says how it ended.
		killLeftBehind(cmd.Process)
	}()
	return p, nil
}

// Done is closed when the process has exited and what it left behind has ended.
func (p *Process) Done() <-chan struct{} {
	return p.done
}

// State says how the process ended. It is nil until [Process.Done] is closed.
func (p *Process) State() *os.ProcessState {
	select {
	case <-p.done:
		return p.cmd.ProcessState
	default:
		return nil
	}
}

// Exited reports whether the process has exited, and its exit code. The code is
// -1 when a signal ended the process.
func (p *Process) Exited() (code int, exited bool) {
	state := p.State()
	if state == nil {
		return 0, false
	}
	return state.ExitCode(), true
}

// Stop ends the process and its children: first politely, where the system has a way
// to, then by force. It returns an error when that did not end it, and does nothing after
// the process has exited.
func (p *Process) Stop() error {
	if p.State() != nil || askToEnd(p.cmd.Process) && p.wait(politeWait) {
		return nil
	}
	err := killProcessTree(p.cmd.Process)
	if p.wait(stopWait) {
		return nil
	}
	return errors.Join(fmt.Errorf("process %d did not end after it was killed", p.cmd.Process.Pid), err)
}

func (p *Process) wait(limit time.Duration) (exited bool) {
	select {
	case <-p.done:
		return true
	case <-time.After(limit):
		return false
	}
}
