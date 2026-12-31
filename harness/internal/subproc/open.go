package subproc

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

// openWait is how long a program that opens something may take to fail. Some stay running
// for as long as the user looks at it.
const openWait = 3 * time.Second

// OpenPage shows the page at a web address in the user's browser. The user's own choice in
// BROWSER counts on every system.
func OpenPage(address string) error {
	return launchFirst(append(browserCommands(os.Getenv, address), openCommands(runtime.GOOS, os.Getenv, address)...))
}

// OpenFile shows a file in the program that the user has for files of its kind.
func OpenFile(path string) error {
	return launchFirst(openCommands(runtime.GOOS, os.Getenv, path))
}

// ErrProgram means that a file is not something to look at, but would run.
var ErrProgram = errors.New("the file is a program")

// OpenDocument is [OpenFile] for a file that someone else made, such as a model. It returns
// [ErrProgram] if opening the file would run it.
func OpenDocument(path string) error {
	runs, err := isProgram(path)
	if err != nil {
		return err
	}
	if runs {
		return ErrProgram
	}
	return OpenFile(path)
}

// launchFirst runs the first of the commands that works.
func launchFirst(commands [][]string) error {
	var failed []error
	for _, argv := range commands {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		err := Launch(argv, openWait)
		if err == nil {
			return nil
		}
		failed = append(failed, fmt.Errorf("%s: %w", argv[0], err))
	}
	return cmp.Or(errors.Join(failed...), errors.New("found none that can be started from here"))
}

// openCommands returns the commands of a system that may open a web address or a file, the
// best first. Elsewhere than on macOS and Windows they need a display, and without one some
// of them start a browser that takes over the terminal.
func openCommands(system string, getenv func(string) string, target string) [][]string {
	switch system {
	case "darwin":
		return [][]string{{"open", target}}
	case "windows":
		return [][]string{{"rundll32", "url.dll,FileProtocolHandler", target}}
	}
	var commands [][]string
	if getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != "" {
		commands = append(commands, []string{"xdg-open", target}, []string{"gio", "open", target}, []string{"x-www-browser", target})
	}
	return append(commands, []string{"wslview", target})
}

// browserCommands returns the commands in BROWSER.
func browserCommands(getenv func(string) string, address string) [][]string {
	var commands [][]string
	for _, own := range strings.Split(getenv("BROWSER"), string(os.PathListSeparator)) {
		if argv := browserCommand(own, address); argv != nil {
			commands = append(commands, argv)
		}
	}
	return commands
}

// browserCommand reads one entry of BROWSER: the path of a program, or a command whose %s
// stands for the address. It returns nil for an empty entry.
func browserCommand(entry, address string) []string {
	argv := strings.Fields(entry)
	if len(argv) == 0 {
		return nil
	}
	if _, err := exec.LookPath(strings.TrimSpace(entry)); err == nil {
		argv = []string{strings.TrimSpace(entry)}
	}
	if !strings.Contains(entry, "%s") {
		return append(argv, address)
	}
	for i := range argv {
		argv[i] = strings.ReplaceAll(argv[i], "%s", address)
	}
	return argv
}
