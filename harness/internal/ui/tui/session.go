package tui

import (
	"os"
	"path/filepath"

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

func (m Model) tracePath() string {
	return filepath.Join(m.opt.Workspace, ".muxon", "sessions", m.opt.SessionID, "trace.jsonl")
}

func (m Model) hasTrace() bool {
	_, err := os.Stat(m.tracePath())
	return err == nil
}

func (m Model) sessionText(copyErr error) string {
	text := "session " + m.opt.SessionID
	if copyErr == nil {
		text += " · copied to clipboard"
	} else {
		text += " · could not copy: " + shortError(copyErr)
	}
	if !m.hasTrace() {
		return text + "\nno trace yet · it is written when a goal runs"
	}
	return text + "\ntrace " + m.tracePath()
}

func (m Model) exitText() string {
	if !m.hasTrace() {
		return ""
	}
	return "Session " + m.opt.SessionID + "\nTrace   " + m.tracePath()
}
