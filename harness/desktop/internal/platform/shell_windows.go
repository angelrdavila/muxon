package platform

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"time"
	"unsafe"

	"github.com/charmbracelet/x/xpty"
	"golang.org/x/sys/windows"
)

// How the terminals of this system treat keys.
const (
	// AltTypes is whether Alt types more characters, as Option does on a Mac.
	AltTypes = false
	// ControlCopies is whether Ctrl+C copies when something is selected, and Ctrl+V
	// pastes.
	ControlCopies = true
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

// terminal is a pseudo-console and the programs in it.
type terminal struct {
	console *xpty.ConPty
	// input and output are muxon's ends of the pipes. They close when nothing uses them any
	// longer.
	input, output *os.File
	// shell is the process of the shell. job holds it and every program that it starts,
	// and Windows ends them when muxon ends.
	shell, job windows.Handle

	// mu guards closed, after which Windows must not be asked about the console again.
	mu     sync.Mutex
	closed bool
}

func openTerminal(cmd *exec.Cmd, columns, rows int) (*terminal, error) {
	if err := windows.NewLazySystemDLL("kernel32.dll").NewProc("CreatePseudoConsole").Find(); err != nil {
		return nil, fmt.Errorf("this version of Windows has no pseudo-consoles: %w", err)
	}
	job, err := newJob()
	if err != nil {
		return nil, err
	}
	console, err := xpty.NewConPty(columns, rows)
	if err != nil {
		return nil, errors.Join(err, windows.CloseHandle(job))
	}
	t := &terminal{
		console: console, job: job,
		input: os.NewFile(console.InPipeWriteFd(), "terminal input"), output: os.NewFile(console.OutPipeReadFd(), "terminal output"),
	}
	// The console has its own copies of its ends. The output only ends when no other is open.
	err = errors.Join(windows.CloseHandle(windows.Handle(console.InPipeReadFd())), windows.CloseHandle(windows.Handle(console.OutPipeWriteFd())))
	if err != nil {
		t.hangUp()
		return nil, errors.Join(err, windows.CloseHandle(job))
	}
	if err := t.start(cmd); err != nil {
		t.hangUp()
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
	var pin runtime.Pinner
	pin.Pin(&limits)
	defer pin.Unpin()
	_, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))) //nolint:gosec // G103: the call needs an address
	if err != nil {
		return 0, errors.Join(err, windows.CloseHandle(job))
	}
	return job, nil
}

// start starts the shell. It stands still until it is in the job, so that every program
// that it starts is in there too.
func (t *terminal) start(cmd *exec.Cmd) error {
	if err := heedCtrlC(); err != nil {
		return err
	}
	pid, shell, err := t.console.Spawn(cmd.Path, cmd.Args, &syscall.ProcAttr{
		Dir: cmd.Dir, Env: cmd.Env, Sys: &syscall.SysProcAttr{CreationFlags: windows.CREATE_SUSPENDED},
	})
	if err != nil {
		return err
	}
	t.shell = windows.Handle(shell)
	if err = windows.AssignProcessToJobObject(t.job, t.shell); err == nil {
		err = resume(uint32(pid)) //nolint:gosec // G115: a process number
	}
	if err != nil {
		return errors.Join(err, windows.TerminateProcess(t.shell, 1), windows.CloseHandle(t.shell))
	}
	return nil
}

// heedCtrlC makes the programs that muxon starts from now on end on Ctrl+C. A program
// inherits from the one that started it whether it ignores that, and muxon ignores it when
// it was itself started in a process group of its own.
func heedCtrlC() error {
	ok, _, err := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler").Call(0, 0)
	if ok == 0 {
		return fmt.Errorf("make Ctrl+C work in the terminal: %w", err)
	}
	return nil
}

// resume lets a process run that was started standing still.
func resume(pid uint32) error {
	threads, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return err
	}
	defer func() { _ = windows.CloseHandle(threads) }() // it was only read
	var errs []error
	resumed := false
	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err = windows.Thread32First(threads, &entry); err == nil; err = windows.Thread32Next(threads, &entry) {
		if entry.OwnerProcessID == pid {
			failed := resumeThread(entry.ThreadID)
			errs, resumed = append(errs, failed), resumed || failed == nil
		}
	}
	if resumed {
		return nil
	}
	return fmt.Errorf("let the shell run: %w", errors.Join(append(errs, err)...))
}

func resumeThread(id uint32) error {
	thread, err := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, id)
	if err != nil {
		return err
	}
	_, err = windows.ResumeThread(thread)
	return errors.Join(err, windows.CloseHandle(thread))
}

func (t *terminal) Read(p []byte) (int, error)  { return t.output.Read(p) }
func (t *terminal) Write(p []byte) (int, error) { return t.input.Write(p) }

func (t *terminal) resize(columns, rows int) error {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return nil
	}
	return t.console.Resize(columns, rows)
}

func (t *terminal) wait() int {
	var code uint32
	_, err := windows.WaitForSingleObject(t.shell, windows.INFINITE)
	if err == nil {
		err = windows.GetExitCodeProcess(t.shell, &code)
	}
	_ = windows.CloseHandle(t.shell) // nothing uses it after this
	if err != nil {
		return -1
	}
	return int(code)
}

// hangUp closes the console, which tells its programs, and ends the output once all of it
// was read. Some versions of Windows wait for that, so it does not run on the goroutine of
// the caller.
func (t *terminal) hangUp() {
	t.mu.Lock()
	defer t.mu.Unlock()
	if !t.closed {
		t.closed = true
		go windows.ClosePseudoConsole(windows.Handle(t.console.Fd()))
	}
}

// finish ends the output, because the shell has ended. What is there can still be read.
func (t *terminal) finish() { t.hangUp() }

// end waits a moment for the programs that are left, and then ends them.
func (t *terminal) end() error {
	programs := t.programs()
	left, err := t.remaining()
	if err == nil && left > 0 {
		programs = append(programs, t.programs()...)
		err = windows.TerminateJobObject(t.job, 1)
	}
	if err == nil && left > 0 {
		left, err = t.remaining()
	}
	waitFor(programs)
	err = errors.Join(err, windows.CloseHandle(t.job))
	if err == nil && left > 0 {
		return fmt.Errorf("%d programs of the terminal still run", left)
	}
	return err
}

// programs opens the programs that run in the terminal. One that can't be opened is left
// out, because it has most likely ended.
func (t *terminal) programs() []windows.Handle {
	const basicProcessIDList = 3
	var list struct {
		assigned, listed uint32
		ids              [1024]uintptr
	}
	var pin runtime.Pinner
	pin.Pin(&list)
	defer pin.Unpin()
	err := windows.QueryInformationJobObject(t.job, basicProcessIDList,
		uintptr(unsafe.Pointer(&list)), uint32(unsafe.Sizeof(list)), nil) //nolint:gosec // G103: the call needs an address
	if err != nil && !errors.Is(err, windows.ERROR_MORE_DATA) {
		return nil
	}
	var programs []windows.Handle
	for _, id := range list.ids[:list.listed] {
		if program, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(id)); err == nil { //nolint:gosec // G115: a process number
			programs = append(programs, program)
		}
	}
	return programs
}

// waitFor waits a moment until programs are gone, and closes them. A job no longer counts a
// program shortly before it is gone.
func waitFor(programs []windows.Handle) {
	end := time.Now().Add(patience)
	for _, program := range programs {
		left := max(time.Until(end), 0)
		_, _ = windows.WaitForSingleObject(program, uint32(left.Milliseconds())) //nolint:gosec // G115: at most patience
		_ = windows.CloseHandle(program)                                         // it was only waited for
	}
}

// remaining returns how many programs still run after a while.
func (t *terminal) remaining() (uint32, error) {
	const basicAccounting = 1
	var info struct {
		userTime, kernelTime, periodUserTime, periodKernelTime int64
		pageFaults, processes, active, terminated              uint32
	}
	var pin runtime.Pinner
	pin.Pin(&info)
	defer pin.Unpin()
	for end := time.Now().Add(patience); ; time.Sleep(patience / 50) {
		err := windows.QueryInformationJobObject(t.job, basicAccounting,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info)), nil) //nolint:gosec // G103: the call needs an address
		if err != nil || info.active == 0 || time.Now().After(end) {
			return info.active, err
		}
	}
}
