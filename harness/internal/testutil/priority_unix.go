//go:build unix

package testutil

import (
	"runtime"

	"golang.org/x/sys/unix"
)

// LowPriority reports whether this program gets the CPU after those with the normal
// priority.
func LowPriority() (bool, error) {
	nice, err := unix.Getpriority(unix.PRIO_PROCESS, 0)
	if runtime.GOOS == "linux" {
		// The system call returns 20 minus the nice value there.
		nice = 20 - nice
	}
	return nice > 0, err
}
