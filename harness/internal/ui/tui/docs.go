package tui

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// docsListed is the answer to /docs.
type docsListed struct {
	list app.DocumentList
	err  error
}

// docFailed says why a document could not be opened.
type docFailed struct{ err error }

// openProgram is replaced in tests.
var openProgram = app.OpenInProgram

// docsCommand lists the documents of the project, or opens one by its number in the last list,
// its name or its path.
func (m *Model) docsCommand(arg string) tea.Cmd {
	session, arg := m.session, strings.TrimSpace(arg)
	if arg == "" {
		return func() tea.Msg {
			list, err := app.Documents(context.Background(), session.Project())
			return docsListed{list: list, err: err}
		}
	}
	id := ""
	if n, err := strconv.Atoi(arg); err == nil && n > 0 && n <= len(m.docs) {
		id = m.docs[n-1]
	}
	return func() tea.Msg {
		ctx := context.Background()
		if id == "" {
			list, err := app.Documents(ctx, session.Project())
			if err != nil {
				return docFailed{err}
			}
			d, err := list.Find(arg)
			if err != nil {
				return docFailed{err}
			}
			id = d.ID
		}
		page, err := session.OpenDocument(ctx, id)
		if err != nil {
			return docFailed{err}
		}
		return openShown(page)
	}
}

// openShown opens a file in the user's browser, or in its own program if a page can't show it.
func openShown(page app.PreviewOpened) browserStarted {
	if page.Kind.HasPage() {
		return browserStarted{page: page, err: openBrowser(page.URL)}
	}
	return browserStarted{page: page, err: openProgram(page.File)}
}

func (m *Model) showDocs(msg docsListed) {
	if msg.err != nil {
		m.appendLine("[error] could not list the documents: " + shortError(msg.err))
		return
	}
	m.docs = nil
	var rows []string
	for _, group := range msg.list.Groups() {
		if group.Folder != "" {
			rows = append(rows, group.Folder+"/")
		}
		for _, d := range group.Documents {
			m.docs = append(m.docs, d.ID)
			rows = append(rows, fmt.Sprintf("%3d  %s · %s", len(m.docs), d.Name(), d.Describe(time.Now())))
		}
	}
	if len(m.docs) == 0 {
		m.appendLine("this project has no documents yet · ask for a mock-up or a document")
		return
	}
	m.appendLine(strings.Join(append(rows, "", "/docs and a number or a name opens one"), "\n"))
}
