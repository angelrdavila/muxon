package tui

import (
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// pageShown says that a page has an address that the user can open.
type pageShown struct{ page app.PreviewOpened }

// browserStarted is the end of an attempt to open a page in the user's browser.
type browserStarted struct {
	page app.PreviewOpened
	err  error
}

// openBrowser is replaced in tests.
var openBrowser = subproc.OpenPage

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
	return func() tea.Msg { return openShown(page) }
}

func (m *Model) showPage(page app.PreviewOpened, note string) {
	m.appendLine("[preview] " + page.URL + "\n" + note)
}

func (m *Model) finishBrowser(msg browserStarted) {
	if !msg.page.Kind.HasPage() {
		if msg.err != nil {
			m.appendLine("[error] could not open " + msg.page.File + ": " + shortError(msg.err))
			return
		}
		m.appendLine("opened " + msg.page.Path + " in its own program")
		return
	}
	if msg.err != nil {
		m.appendLine("[error] could not open a browser: " + shortError(msg.err))
		m.showPage(msg.page, "open this address yourself to see "+msg.page.Path)
		return
	}
	m.showPage(msg.page, "opened "+msg.page.Path+" in your browser")
}
