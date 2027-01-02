package watchdog

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	keepDumps   = 10
	firstBuffer = 1 << 20
	maxBuffer   = 64 << 20

	dumpPrefix = "desktop-freeze-"
	dumpTime   = "20060102T150405.000Z"
	dumpSuffix = ".txt"
)

// writeDump writes the stacks of all goroutines to a new file in dir, and returns its path. The
// file holds names of functions, places in the source and addresses, and no values.
func writeDump(dir, version string, now time.Time, stuck time.Duration) (path string, err error) {
	stacks := allStacks(firstBuffer, maxBuffer)
	path = filepath.Join(dir, dumpPrefix+now.UTC().Format(dumpTime)+dumpSuffix)
	file, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	if _, err := fmt.Fprintf(file, `The window of muxon did not respond.

Time:    %s
Version: %s
System:  %s/%s, %s
Process: %d
Stuck:   %s so far

The window runs in goroutine 1. If that is in a system call or a cgo call, the code of the
system or the graphics driver that it waits for is not shown.

`, now.Format(time.RFC3339), version, runtime.GOOS, runtime.GOARCH, runtime.Version(), os.Getpid(), stuck.Round(time.Millisecond)); err != nil {
		return "", err
	}
	if _, err := file.Write(stacks); err != nil {
		return "", err
	}
	return path, file.Sync()
}

// allStacks returns the stacks of all goroutines in a buffer that grows from size up to limit. It
// says so at the end if they need more.
func allStacks(size, limit int) []byte {
	for ; ; size = min(2*size, limit) {
		buffer := make([]byte, size)
		n := runtime.Stack(buffer, true)
		if n < size {
			return buffer[:n]
		}
		if size >= limit {
			return append(buffer, "\n\n... and more goroutines, which did not fit\n"...)
		}
	}
}

// prune removes all but the newest files that writeDump wrote to dir.
func prune(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	var dumps []string
	for _, entry := range entries {
		if entry.Type().IsRegular() && isDump(entry.Name()) {
			dumps = append(dumps, entry.Name())
		}
	}
	for _, name := range dumps[:max(0, len(dumps)-keepDumps)] {
		err = errors.Join(err, os.Remove(filepath.Join(dir, name)))
	}
	return err
}

// isDump reports whether name is exactly one that writeDump gives.
func isDump(name string) bool {
	rest, hasPrefix := strings.CutPrefix(name, dumpPrefix)
	stamp, hasSuffix := strings.CutSuffix(rest, dumpSuffix)
	at, err := time.Parse(dumpTime, stamp)
	return hasPrefix && hasSuffix && err == nil && at.Format(dumpTime) == stamp
}
