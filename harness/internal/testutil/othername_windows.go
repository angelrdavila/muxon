package testutil

import (
	"strings"
	"syscall"
)

func shortName(folder string) string {
	long, err := syscall.UTF16PtrFromString(folder)
	if err != nil {
		return ""
	}
	short := make([]uint16, syscall.MAX_LONG_PATH)
	n, err := syscall.GetShortPathName(long, &short[0], syscall.MAX_LONG_PATH)
	if err != nil || n == 0 || n > syscall.MAX_LONG_PATH {
		return ""
	}
	if name := syscall.UTF16ToString(short[:n]); !strings.EqualFold(name, folder) {
		return name
	}
	return ""
}
