package subproc

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"sync"
	"time"
)

const (
	// stopPatience is how long a program has to end by itself when it is asked to.
	stopPatience = 3 * time.Second
	// killPatience bounds the wait for the end of a program that was killed.
	killPatience = 2 * time.Second
	groupPoll    = 20 * time.Millisecond
)

// Process is a program that [Start] left running.
type Process struct {
	cmd      *exec.Cmd
	done     chan struct{}
	asked    sync.Once
	deadline time.Time
}

// Start starts argv under the same rules as [RunTo] and returns without waiting for its
// end. Its input stays open and empty, because some programs that watch files end when
// their input does. When the program ends, what it started and left behind is stopped too.
// Only a program that moves to a session of its own, as a system service does, escapes that.
func Start(argv []string, opt Options) (*Process, error) {
	cmd, err := groupCommand(context.Background(), argv, opt)
	if err != nil {
		return nil, err
	}
	if _, err := cmd.StdinPipe(); err != nil {
		return nil, fmt.Errorf("open input: %w", err)
	}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	p := &Process{cmd: cmd, done: make(chan struct{})}
	go p.wait()
	return p, nil
}

func (p *Process) wait() {
	defer close(p.done)
	// The state of the program says how it ended. The error repeats that.
	_ = p.cmd.Wait()
	if !groupRuns(p.cmd.Process) {
		return
	}
	p.askToEnd()
	for time.Now().Before(p.deadline) {
		if !groupRuns(p.cmd.Process) {
			return
		}
		time.Sleep(groupPoll)
	}
	// Nothing is left to do when the last program ended just now.
	_ = killProcessTree(p.cmd.Process)
}

// Done is closed when the program and what it started have ended.
func (p *Process) Done() <-chan struct{} { return p.done }

// State says how the program ended. It is nil until [Process.Done] is closed.
func (p *Process) State() *os.ProcessState {
	select {
	case <-p.done:
		return p.cmd.ProcessState
	default:
		return nil
	}
}

// Stop asks the program and everything it started to end, and kills what still runs
// after a few seconds. It returns when they have ended. Windows has no such request for
// a program without a window, so there they are killed at once.
func (p *Process) Stop() error {
	p.askToEnd()
	select {
	case <-p.done:
		return nil
	case <-time.After(time.Until(p.deadline)):
	}
	killErr := killProcessTree(p.cmd.Process)
	select {
	case <-p.done:
		return nil
	case <-time.After(killPatience):
		return errors.Join(fmt.Errorf("process %d still runs after it was killed", p.cmd.Process.Pid), killErr)
	}
}

// askToEnd asks once, and sets when the wait for the answer is over.
func (p *Process) askToEnd() {
	p.asked.Do(func() {
		p.deadline = time.Now().Add(stopPatience)
		select {
		case <-p.done:
		default:
			// It is killed later when it could not be asked.
			_ = endProcessTree(p.cmd.Process)
		}
	})
}
