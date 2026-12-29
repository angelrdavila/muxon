package platform

import (
	"errors"
	"fmt"
	"os/exec"
	"sync"
	"time"
	"unsafe"

	"github.com/charmbracelet/x/xpty"
	"golang.org/x/sys/windows"
)

// userShell returns the shell that the user has set in SHELL, which Windows itself does
// not use, or else PowerShell, which is a part of Windows, or else the command prompt.
func userShell(env []string) string {
	for _, shell := range []string{value(env, "SHELL"), "powershell.exe", value(env, "ComSpec")} {
		if path, err := exec.LookPath(shell); err == nil {
			return path
		}
	}
	return "cmd.exe"
}

// language returns nothing, because Windows programs ask the system for it.
func language([]string) []string { return nil }

// terminal is a pseudo-console and the programs in it. Its pipes close when nothing uses
// them any longer, because the library reads and writes them by number.
type terminal struct {
	console *xpty.ConPty
	cmd     *exec.Cmd
	// job holds every program that the shell starts. Windows ends them when muxon does.
	job    windows.Handle
	closed sync.Once
}

func openTerminal(cmd *exec.Cmd, columns, rows int) (*terminal, error) {
	job, err := newJob()
	if err != nil {
		return nil, err
	}
	console, err := xpty.NewConPty(columns, rows)
	if err != nil {
		return nil, errors.Join(err, windows.CloseHandle(job))
	}
	t := &terminal{console: console, cmd: cmd, job: job}
	cmd.SysProcAttr = nil // the pseudo-console has no window that could show
	err = console.Start(cmd)
	if err == nil {
		if err = t.adopt(cmd.Process.Pid); err != nil {
			err = errors.Join(err, cmd.Process.Kill())
		}
	}
	if err != nil {
		t.hangUp(0)
		return nil, errors.Join(err, windows.CloseHandle(job))
	}
	return t, nil
}

func newJob() (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, err
	}
	var limits windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))) //nolint:gosec // G103: the call needs an address
	if err != nil {
		return 0, errors.Join(err, windows.CloseHandle(job))
	}
	return job, nil
}

// adopt puts the shell into the job, and with it the programs that it will start.
func (t *terminal) adopt(pid int) error {
	shell, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(pid)) //nolint:gosec // G115: a process number
	if err != nil {
		return err
	}
	return errors.Join(windows.AssignProcessToJobObject(t.job, shell), windows.CloseHandle(shell))
}

func (t *terminal) Read(p []byte) (int, error)     { return t.console.Read(p) }
func (t *terminal) Write(p []byte) (int, error)    { return t.console.Write(p) }
func (t *terminal) resize(columns, rows int) error { return t.console.Resize(columns, rows) }

func (t *terminal) wait() int {
	state, err := t.cmd.Process.Wait()
	if err != nil {
		return -1
	}
	return state.ExitCode()
}

// hangUp closes the console, which tells its programs, and ends the output once all of it
// was read. Some versions of Windows wait for that, so it does not run on the goroutine of
// the caller.
func (t *terminal) hangUp(time.Duration) {
	go t.closed.Do(func() { windows.ClosePseudoConsole(windows.Handle(t.console.Fd())) })
}

// end waits a moment for the programs that are left, and then ends them.
func (t *terminal) end() error {
	left, err := t.remaining()
	if err == nil && left > 0 {
		err = windows.TerminateJobObject(t.job, 1)
	}
	if err == nil && left > 0 {
		left, err = t.remaining()
	}
	err = errors.Join(err, windows.CloseHandle(t.job))
	if err == nil && left > 0 {
		return fmt.Errorf("%d programs of the terminal still run", left)
	}
	return err
}

// remaining returns how many programs still run after a while.
func (t *terminal) remaining() (uint32, error) {
	const basicAccounting = 1
	var info struct {
		userTime, kernelTime, periodUserTime, periodKernelTime int64
		pageFaults, processes, active, terminated              uint32
	}
	for end := time.Now().Add(patience); ; time.Sleep(patience / 50) {
		err := windows.QueryInformationJobObject(t.job, basicAccounting, uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil) //nolint:gosec // G103: the call needs an address
		if err != nil || info.active == 0 || time.Now().After(end) {
			return info.active, err
		}
	}
}
