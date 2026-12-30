//go:build windows

package filelock

import (
	"errors"
	"os"
	"syscall"
	"unsafe"
)

const (
	failImmediately = 0x1
	exclusive       = 0x2
	// lockAt is where the locked byte is. It is far behind the content, because nobody else
	// can read what is locked.
	lockAt = 0x7fffffff

	errLockViolation = syscall.Errno(33)
)

var lockFileEx = syscall.NewLazyDLL("kernel32.dll").NewProc("LockFileEx")

func try(file *os.File) error {
	at := syscall.Overlapped{Offset: lockAt}
	ok, _, err := lockFileEx.Call(file.Fd(), exclusive|failImmediately, 0, 1, 0, uintptr(unsafe.Pointer(&at))) //nolint:gosec // G103: LockFileEx needs a pointer
	switch {
	case ok != 0:
		return nil
	case errors.Is(err, errLockViolation), errors.Is(err, syscall.ERROR_IO_PENDING):
		return ErrHeld
	}
	return os.NewSyscallError("LockFileEx", err)
}
