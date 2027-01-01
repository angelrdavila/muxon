//go:build unix

package subproc

import (
	"log/slog"
	"os"
	"os/exec"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// lowerNice is the nice value of commands with a lower priority. The normal one is 0, and 19
// is the lowest priority.
const lowerNice = 10

// setProcessGroup starts cmd in its own process group so the whole group can be killed.
func setProcessGroup(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
}

// startLower does nothing, because only a running program can get another priority.
func startLower(*exec.Cmd) {}

// lower gives the process group led by p a lower priority, which the programs that it starts
// later inherit. The system refuses when p has an even lower one from muxon.
func lower(p *os.Process) {
	if err := unix.Setpriority(unix.PRIO_PGRP, p.Pid, lowerNice); err != nil {
		slog.Debug("a command keeps its priority", "err", err)
	}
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
