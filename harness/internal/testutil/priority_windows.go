package testutil

import "golang.org/x/sys/windows"

// LowPriority reports whether this program gets the CPU after those with the normal
// priority.
func LowPriority() (bool, error) {
	class, err := windows.GetPriorityClass(windows.CurrentProcess())
	return class == windows.BELOW_NORMAL_PRIORITY_CLASS || class == windows.IDLE_PRIORITY_CLASS, err
}
