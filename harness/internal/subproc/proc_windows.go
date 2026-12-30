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
)

// setProcessGroup starts cmd in a new console process group, detached from Ctrl+C sent to the harness.
func setProcessGroup(cmd *exec.Cmd) {
	addFlags(cmd, syscall.CREATE_NEW_PROCESS_GROUP)
}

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

// endProcessTree kills p and its descendants, because a program without a window can't be
// asked to end.
func endProcessTree(p *os.Process) error { return killProcessTree(p) }

// groupRuns always reports false. Windows has no list of what an ended program started.
func groupRuns(*os.Process) bool { return false }
