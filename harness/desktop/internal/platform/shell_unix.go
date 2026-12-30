//go:build unix

package platform

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/creack/pty"
	"golang.org/x/sys/unix"
)

// userShell returns the shell that the user has set.
func userShell(env []string) string {
	if shell := value(env, "SHELL"); shell != "" {
		return shell
	}
	return "/bin/sh"
}

// terminal is a pseudo-terminal and the programs in it.
type terminal struct {
	file *os.File
	cmd  *exec.Cmd
	all  family
	// over is set when the shell has ended, and late is how much was read since.
	over atomic.Bool
	late atomic.Int64
}

// maxLate is more than a system keeps of the output that nobody has read. What comes after
// that is from a program that detached itself from the shell.
const maxLate = 1 << 20

func openTerminal(cmd *exec.Cmd, columns, rows int) (*terminal, error) {
	file, tty, err := openPty(columns, rows)
	if err != nil {
		return nil, err
	}
	asTerminalApp(cmd)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = tty, tty, tty
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true, Setctty: true}
	err = cmd.Start()
	_ = tty.Close() // the shell has its own
	if err != nil {
		_ = file.Close() // nothing was written to it
		return nil, err
	}
	return &terminal{file: file, cmd: cmd, all: family{shell: cmd.Process.Pid, known: map[int]string{}}}, nil
}

// openPty returns both ends of a new pseudo-terminal. Closing the first one ends a read
// from it that waits, which needs a file that does not block.
func openPty(columns, rows int) (file, tty *os.File, err error) {
	blocking, tty, err := pty.Open()
	if err != nil {
		return nil, nil, err
	}
	defer func() {
		_ = blocking.Close() // file is another handle for the same terminal
		if err != nil {
			_ = tty.Close() // nothing was written to it
		}
	}()
	if err := pty.Setsize(blocking, winsize(columns, rows)); err != nil {
		return nil, nil, err
	}
	fd, err := unix.FcntlInt(blocking.Fd(), unix.F_DUPFD_CLOEXEC, 0)
	if err != nil {
		return nil, nil, err
	}
	if err := unix.SetNonblock(fd, true); err != nil {
		return nil, nil, fmt.Errorf("%w, %v", err, unix.Close(fd))
	}
	return os.NewFile(uintptr(fd), blocking.Name()), tty, nil
}

func winsize(columns, rows int) *pty.Winsize {
	fit := func(cells int) uint16 { return uint16(min(max(cells, 1), 1<<15)) } //nolint:gosec // G115: within the bounds
	return &pty.Winsize{Cols: fit(columns), Rows: fit(rows)}
}

// Read returns what the programs wrote, however late it is read. Once the shell has ended
// it does not wait long for more.
func (t *terminal) Read(p []byte) (int, error) {
	if !t.over.Load() {
		return t.file.Read(p)
	}
	err := t.file.SetReadDeadline(time.Now().Add(lastWords))
	n := 0
	if err == nil && t.late.Load() < maxLate {
		n, err = t.file.Read(p)
		t.late.Add(int64(n))
	}
	if n > 0 {
		return n, nil
	}
	t.hangUp()
	return 0, errors.Join(io.EOF, err)
}

func (t *terminal) Write(p []byte) (int, error) { return t.file.Write(p) }

func (t *terminal) resize(columns, rows int) error {
	conn, err := t.file.SyscallConn()
	if err != nil {
		return err
	}
	size := winsize(columns, rows)
	var failed error
	err = conn.Control(func(fd uintptr) {
		failed = unix.IoctlSetWinsize(int(fd), unix.TIOCSWINSZ, &unix.Winsize{Col: size.Cols, Row: size.Rows}) //nolint:gosec // G115: a file descriptor
	})
	if err != nil {
		return err
	}
	return failed
}

func (t *terminal) wait() int {
	_ = t.cmd.Wait() // the state says more than the error
	state := t.cmd.ProcessState
	if state == nil {
		return -1
	}
	if status, ok := state.Sys().(syscall.WaitStatus); ok && status.Signaled() {
		return 128 + int(status.Signal())
	}
	return state.ExitCode()
}

// hangUp closes the terminal. The system tells the shell and the program in front.
func (t *terminal) hangUp() {
	_ = t.file.Close() // it can be closed already
}

// finish ends the output, because the shell has ended. What is there can still be read.
func (t *terminal) finish() {
	t.over.Store(true)
	if err := t.file.SetReadDeadline(time.Now().Add(lastWords)); err != nil {
		t.hangUp()
	}
}

// end ends every program that is left.
func (t *terminal) end() error {
	left, err := t.all.signal(syscall.SIGHUP)
	if len(left) > 0 || err != nil {
		left, err = t.all.signal(syscall.SIGKILL)
	}
	if err != nil {
		return fmt.Errorf("list the programs in the terminal: %w", err)
	}
	if len(left) == 0 {
		return nil
	}
	var names []string
	for _, p := range left {
		names = append(names, fmt.Sprintf("%s (process %d)", p.name, p.pid))
	}
	return fmt.Errorf("these programs still run: %s", strings.Join(names, ", "))
}

// process is a program that runs.
type process struct {
	pid, parent, session int
	// started tells two processes apart that had the same number one after the other.
	started, name string
}

// family is a shell with the programs that it started. A program that detached itself
// from the shell, as a service does, is not one of them.
type family struct {
	shell int
	// known are the programs seen so far, by number. One can lose its parent when that
	// ends.
	known map[int]string
}

func (f *family) running() ([]process, error) {
	all, err := processes()
	if err != nil {
		return nil, err
	}
	in := map[int]bool{f.shell: true}
	var found []process
	for more := true; more; {
		more = false
		rest := all[:0:0]
		for _, p := range all {
			if p.pid != f.shell && p.session != f.shell && !in[p.parent] && f.known[p.pid] != p.started {
				rest = append(rest, p)
				continue
			}
			in[p.pid], f.known[p.pid], more = true, p.started, true
			found = append(found, p)
		}
		all = rest
	}
	return found, nil
}

// signal sends sig to every program, and returns those that are left after a while.
func (f *family) signal(sig syscall.Signal) ([]process, error) {
	told := map[int]bool{}
	for end := time.Now().Add(patience); ; time.Sleep(patience / 50) {
		left, err := f.running()
		if err == nil && len(left) == 0 || time.Now().After(end) {
			return left, err
		}
		for _, p := range left {
			if !told[p.pid] {
				told[p.pid] = true
				_ = syscall.Kill(p.pid, sig)             // it can have ended, or belong to another user
				_ = syscall.Kill(p.pid, syscall.SIGCONT) // a stopped program would not see sig
			}
		}
	}
}
