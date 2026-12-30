//go:build unix

package subproc

import (
	"os"
	"os/exec"
	"syscall"
	"time"
)

// setProcessGroup starts cmd in its own process group so the whole group can be killed.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

func hideWindow(*exec.Cmd) {}

func passFiles(cmd *exec.Cmd, files []*os.File) { cmd.ExtraFiles = files }

// killProcessTree sends SIGKILL to the process group led by p, falling back to p alone.
func killProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	if err := syscall.Kill(-p.Pid, syscall.SIGKILL); err != nil {
		return p.Kill()
	}
	return nil
}

// askToEnd sends SIGTERM to the process group led by p, and reports whether it could.
func askToEnd(p *os.Process) bool {
	return syscall.Kill(-p.Pid, syscall.SIGTERM) == nil
}

const (
	// leftBehindWait bounds the wait for killed programs, because Linux still counts
	// those that nobody reaps.
	leftBehindWait = time.Second
	leftBehindPoll = 5 * time.Millisecond
)

// killLeftBehind ends what is left of the process group of p, which has just ended, and
// waits until it is gone. The signal fails when nothing is left.
func killLeftBehind(p *os.Process) {
	for end := time.Now().Add(leftBehindWait); syscall.Kill(-p.Pid, syscall.SIGKILL) == nil && time.Now().Before(end); {
		time.Sleep(leftBehindPoll)
	}
}
