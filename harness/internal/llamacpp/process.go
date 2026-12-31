package llamacpp

import (
	"context"
	"os"
	"os/exec"
	"syscall"
)

// startProcess launches a command detached from the terminal and returns the
// running process.
func startProcess(ctx context.Context, name string, args []string) (*os.Process, error) {
	cmd := exec.Command(name, args...)
	cmd.Stdout = os.Stderr
	cmd.Stderr = os.Stderr
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return cmd.Process, nil
}

// kill sends SIGKILL to a process, ignoring errors if it already exited.
func kill(p *os.Process) error {
	return p.Signal(syscall.SIGKILL)
}