package platform

import (
	"os"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

var hangUps = []os.Signal{os.Interrupt, windows.SIGTERM}

func consoleSize() (columns, rows int, err error) {
	var info windows.ConsoleScreenBufferInfo
	if err := windows.GetConsoleScreenBufferInfo(windows.Handle(os.Stdout.Fd()), &info); err != nil {
		return 0, 0, err
	}
	return int(info.Window.Right-info.Window.Left) + 1, int(info.Window.Bottom-info.Window.Top) + 1, nil
}

// alive reports whether a process runs.
func alive(pid int) bool {
	process, err := windows.OpenProcess(windows.SYNCHRONIZE, false, uint32(pid))
	if err != nil {
		return false
	}
	defer func() { _ = windows.CloseHandle(process) }()
	event, err := windows.WaitForSingleObject(process, 0)
	return err == nil && event == uint32(windows.WAIT_TIMEOUT)
}

func TestCtrlCWhenMuxonIgnoresIt(t *testing.T) {
	ignore := windows.NewLazySystemDLL("kernel32.dll").NewProc("SetConsoleCtrlHandler")
	if ok, _, err := ignore.Call(0, 1); ok == 0 {
		t.Fatal(err)
	}
	s := play(t, "silent")
	s.expect("ready")
	s.send("\x03")
	select {
	case <-s.ended:
	case <-time.After(20 * time.Second):
		t.Error("the program still runs after Ctrl+C")
	}
}
