package tui

import (
	"os"
	"strings"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"
)

type textCopied struct {
	err error
}

// writeClipboard is replaced in tests.
var writeClipboard = clipboard.WriteAll

func copyText(text string) tea.Cmd {
	return func() tea.Msg {
		return textCopied{err: writeClipboard(text)}
	}
}

func (m Model) hasTrace() bool {
	_, err := os.Stat(m.session.TracePath())
	return err == nil
}

func (m Model) sessionText(copyErr error) string {
	text := "session " + m.opt.SessionID
	if copyErr == nil {
		text += " · copied to clipboard"
	} else {
		text += " · could not copy: " + shortError(copyErr)
	}
	if w := m.session.Worktree(); w != nil {
		text += "\nbranch " + w.Branch + "\nworktree " + w.Folder
	}
	if m.session.Incognito() {
		return text + "\nincognito · files are in " + m.session.Workspace() + " until you close the chat"
	}
	if m.session.NoProject() {
		text += "\nno project · files are in " + m.session.Workspace()
	}
	if !m.hasTrace() {
		return text + "\nno trace yet · it is written when a goal runs"
	}
	return text + "\ntrace " + m.session.TracePath()
}

func (m Model) exitText() string {
	if left := m.session.Left(); left != nil {
		return "Something of the incognito chat could not be deleted. muxon tries again when it starts the next time: " + left.Error()
	}
	var lines []string
	if m.hasTrace() {
		lines = append(lines, "Session "+m.opt.SessionID, "Trace   "+m.session.TracePath())
	}
	if w := m.session.Worktree(); w != nil {
		if _, err := os.Stat(w.Folder); err == nil {
			lines = append(lines, "Branch  "+w.Branch, "Folder  "+w.Folder)
		}
	}
	if m.session.NoProject() && m.hasTrace() {
		lines = append(lines, "Folder  "+m.session.Workspace(), "Resume  muxon resume --no-project "+m.opt.SessionID)
	}
	return strings.Join(lines, "\n")
}
