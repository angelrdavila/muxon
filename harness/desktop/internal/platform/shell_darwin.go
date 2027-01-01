package platform

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// How the terminals of this system treat keys.
const (
	// AltTypes is whether Alt types more characters, as Option does on a Mac.
	AltTypes = true
	// ControlCopies is whether Ctrl+C copies when something is selected, and Ctrl+V
	// pastes.
	ControlCopies = false
)

// asTerminalApp starts a login shell, because on macOS nothing else has read the profile
// of the user before. The dash in the name is how the system itself asks any shell for it.
func asTerminalApp(cmd *exec.Cmd) { cmd.Args[0] = "-" + filepath.Base(cmd.Path) }

// language returns the settings for the language of the user, if env has none. The system
// does not give any to an app, and without them programs break letters such as é.
func language(env []string) []string {
	for _, key := range []string{"LC_ALL", "LC_CTYPE", "LANG"} {
		if value(env, key) != "" {
			return nil
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	if out, err := subproc.Command(ctx, "/usr/bin/defaults", "read", "-g", "AppleLocale").Output(); err == nil {
		region, _, _ := strings.Cut(strings.TrimSpace(string(out)), "@")
		name := filepath.Base(region) + ".UTF-8"
		if _, err := os.Stat(filepath.Join("/usr/share/locale", name)); err == nil {
			return []string{"LANG=" + name}
		}
	}
	return []string{"LC_CTYPE=UTF-8"}
}

// zombie is the state of a process that ended and still has its number.
const zombie = 5

// processes returns the programs that run on this computer.
func processes() ([]process, error) {
	list, err := unix.SysctlKinfoProcSlice("kern.proc.all")
	if err != nil {
		return nil, err
	}
	var all []process
	for i := range list {
		info := &list[i]
		pid := int(info.Proc.P_pid)
		session, err := unix.Getsid(pid)
		if err != nil || info.Proc.P_stat == zombie {
			continue
		}
		start := info.Proc.P_starttime
		all = append(all, process{
			pid: pid, parent: int(info.Eproc.Ppid), session: session,
			started: fmt.Sprintf("%d.%06d", start.Sec, start.Usec), name: unix.ByteSliceToString(info.Proc.P_comm[:]),
		})
	}
	return all, nil
}
