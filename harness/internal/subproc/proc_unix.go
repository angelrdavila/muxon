//go:build unix

package subproc

import (
	"os"
	"os/exec"
	"syscall"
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

// endProcessTree asks the process group led by p to end.
func endProcessTree(p *os.Process) error {
	return syscall.Kill(-p.Pid, syscall.SIGTERM)
}

// groupRuns reports whether a program of the group led by p still runs. macOS answers
// with an error when only ended programs are left.
func groupRuns(p *os.Process) bool {
	return syscall.Kill(-p.Pid, 0) == nil
}
