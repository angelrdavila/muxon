package platform

import (
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
)

// How the terminals of this system treat keys.
const (
	// AltTypes is whether Alt types more characters, as Option does on a Mac.
	AltTypes = false
	// ControlCopies is whether Ctrl+C copies when something is selected, and Ctrl+V
	// pastes.
	ControlCopies = false
)

// asTerminalApp leaves cmd as it is. On Linux the profile of the user was read when they
// logged in, and a terminal app starts an ordinary shell.
func asTerminalApp(*exec.Cmd) {}

// language returns nothing, because on Linux the session of the user has these settings.
func language([]string) []string { return nil }

// processes returns the programs that run on this computer.
func processes() ([]process, error) {
	entries, err := os.ReadDir("/proc")
	if err != nil {
		return nil, err
	}
	var all []process
	for _, entry := range entries {
		pid, err := strconv.Atoi(entry.Name())
		if err != nil {
			continue
		}
		stat, err := os.ReadFile(filepath.Join("/proc", entry.Name(), "stat")) //nolint:gosec // G304: a file of the kernel
		if err != nil {
			continue
		}
		if p, ok := parseStat(pid, string(stat)); ok {
			all = append(all, p)
		}
	}
	return all, nil
}

// parseStat reads a line of /proc/<pid>/stat, as proc_pid_stat(5) describes it. The name
// is in brackets and can have any character in it. ok is false for a process that ended.
func parseStat(pid int, stat string) (p process, ok bool) {
	open, end := strings.IndexByte(stat, '('), strings.LastIndexByte(stat, ')')
	if open < 0 || end < open {
		return process{}, false
	}
	fields := strings.Fields(stat[end+1:])
	if len(fields) < 20 || fields[0] == "Z" || fields[0] == "X" {
		return process{}, false
	}
	parent, errParent := strconv.Atoi(fields[1])
	session, errSession := strconv.Atoi(fields[3])
	return process{pid: pid, parent: parent, session: session, started: fields[19], name: stat[open+1 : end]}, errParent == nil && errSession == nil
}
