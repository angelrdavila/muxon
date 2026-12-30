package tui

import (
	"cmp"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"runtime"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

// browserWait is how long a program that opens a browser may take to fail. Some stay
// running for as long as the browser does.
const browserWait = 3 * time.Second

// pageShown says that a page has an address that the user can open.
type pageShown struct{ page app.PreviewOpened }

// browserStarted is the end of an attempt to open a page in the user's browser.
type browserStarted struct {
	page app.PreviewOpened
	err  error
}

// openBrowser is replaced in tests.
var openBrowser = func(address string) error {
	return startBrowser(browserCommands(runtime.GOOS, os.Getenv, address))
}

// previewCommand opens the page that was shown last in the user's browser.
func (m *Model) previewCommand(arg string) tea.Cmd {
	if strings.TrimSpace(arg) != "" {
		m.appendLine("usage: /preview")
		return nil
	}
	page, ok := m.session.LastPreview()
	if !ok {
		m.appendLine("no page to open yet · ask for a mock-up of a screen")
		return nil
	}
	return func() tea.Msg { return browserStarted{page: page, err: openBrowser(page.URL)} }
}

func (m *Model) showPage(page app.PreviewOpened, note string) {
	m.appendLine("[preview] " + page.URL + "\n" + note)
}

func (m *Model) finishBrowser(msg browserStarted) {
	if msg.err != nil {
		m.appendLine("[error] could not open a browser: " + shortError(msg.err))
		m.showPage(msg.page, "open this address yourself to see "+msg.page.Path)
		return
	}
	m.showPage(msg.page, "opened "+msg.page.Path+" in your browser")
}

// startBrowser runs the first of the commands that works.
func startBrowser(commands [][]string) error {
	var failed []error
	for _, argv := range commands {
		if _, err := exec.LookPath(argv[0]); err != nil {
			continue
		}
		err := subproc.Launch(argv, browserWait)
		if err == nil {
			return nil
		}
		failed = append(failed, fmt.Errorf("%s: %w", argv[0], err))
	}
	return cmp.Or(errors.Join(failed...), errors.New("found none that can be started from here"))
}

// browserCommands returns the commands that may open an address, the best first. The
// user's own choice in BROWSER counts on every system. Elsewhere than on macOS and Windows
// a browser needs a display, and without one some of the commands start a browser that
// takes over the terminal.
func browserCommands(system string, getenv func(string) string, address string) [][]string {
	var commands [][]string
	for _, own := range strings.Split(getenv("BROWSER"), string(os.PathListSeparator)) {
		if argv := browserCommand(own, address); argv != nil {
			commands = append(commands, argv)
		}
	}
	switch system {
	case "darwin":
		return append(commands, []string{"open", address})
	case "windows":
		return append(commands, []string{"rundll32", "url.dll,FileProtocolHandler", address})
	}
	if getenv("DISPLAY") != "" || getenv("WAYLAND_DISPLAY") != "" {
		commands = append(commands, []string{"xdg-open", address}, []string{"gio", "open", address}, []string{"x-www-browser", address})
	}
	return append(commands, []string{"wslview", address})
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
