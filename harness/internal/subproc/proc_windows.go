//go:build windows

package subproc

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"

	"golang.org/x/sys/windows"
)

// setProcessGroup starts cmd in a new console process group, detached from Ctrl+C sent to the harness.
func setProcessGroup(cmd *exec.Cmd) {
	addFlags(cmd, syscall.CREATE_NEW_PROCESS_GROUP)
}

// startLower makes cmd start below the normal priority. The programs that it starts inherit
// that. It changes nothing when muxon itself has a lower priority, which cmd then inherits.
func startLower(cmd *exec.Cmd) {
	if own, err := windows.GetPriorityClass(windows.CurrentProcess()); err == nil && own == windows.IDLE_PRIORITY_CLASS {
		return
	}
	addFlags(cmd, windows.BELOW_NORMAL_PRIORITY_CLASS)
}

// lower does nothing, because [startLower] did it.
func lower(*os.Process) {}

// createNoWindow gives a program a console without a window. Programs that it starts
// share that console.
const createNoWindow = 0x08000000

// hasConsole is replaced in tests.
var hasConsole = sync.OnceValue(func() bool {
	codePage, _, _ := syscall.NewLazyDLL("kernel32.dll").NewProc("GetConsoleCP").Call()
	return codePage != 0
})

func hideWindow(cmd *exec.Cmd) {
	if !hasConsole() {
		addFlags(cmd, createNoWindow)
	}
}

func addFlags(cmd *exec.Cmd, flags uint32) {
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.CreationFlags |= flags
}

func passFiles(cmd *exec.Cmd, files []*os.File) {
	for _, f := range files {
		cmd.SysProcAttr.AdditionalInheritedHandles = append(cmd.SysProcAttr.AdditionalInheritedHandles, syscall.Handle(f.Fd()))
	}
}

// killProcessTree force-kills p and its descendants with taskkill, falling back to p alone.
func killProcessTree(p *os.Process) error {
	if p == nil {
		return nil
	}
	taskkill := "taskkill"
	if root := os.Getenv("SystemRoot"); root != "" {
		taskkill = filepath.Join(root, "System32", "taskkill.exe")
	}
	if err := Command(context.Background(), taskkill, "/T", "/F", "/PID", strconv.Itoa(p.Pid)).Run(); err != nil {
		return p.Kill()
	}
	return nil
}

// askToEnd does nothing, because only programs in the same console can be asked.
func askToEnd(*os.Process) bool { return false }

// killLeftBehind does nothing, because the children of a process that ended can't be
// found any more.
func killLeftBehind(*os.Process) {}
