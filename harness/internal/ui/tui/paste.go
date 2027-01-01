package tui

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/atotto/clipboard"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// readClipboard is replaced in tests.
var readClipboard = clipboard.ReadAll

// pasted is what a paste puts into the prompt.
type pasted struct {
	text     string
	pictures []app.Attachment
	err      error
}

// pasteKey starts a paste if the user asked for one. Most terminals paste text on their
// own and send it like typed text. What is left is ctrl+v where the terminal passes it on,
// alt+v for the others, and the empty text that some send for a picture.
func (m *Model) pasteKey(msg tea.KeyMsg) tea.Cmd {
	switch {
	case msg.String() == "alt+v":
		return m.pastePictures()
	case msg.String() == "ctrl+v", msg.Paste && len(msg.Runes) == 0:
	default:
		return nil
	}
	m.pasting++
	session := m.session
	return func() tea.Msg {
		text, err := readClipboard()
		if err != nil {
			text = ""
		}
		text, pictures, err := session.Paste(context.Background(), text)
		return pasted{text, pictures, err}
	}
}

func (m *Model) pastePictures() tea.Cmd {
	m.pasting++
	session := m.session
	return func() tea.Msg {
		pictures, err := session.PastePictures(context.Background())
		return pasted{pictures: pictures, err: err}
	}
}

// finishPaste shows what goes with the next goal, before the user sends it.
func (m *Model) finishPaste(msg pasted) tea.Cmd {
	m.pasting--
	for _, picture := range msg.pictures {
		if len(m.attached) == app.MaxPictures {
			if !errors.Is(msg.err, app.ErrTooManyPictures) {
				msg.err = errors.Join(msg.err, app.ErrTooManyPictures)
			}
			break
		}
		m.attached = append(slices.Clip(m.attached), picture)
		m.appendLine(fmt.Sprintf("[harness] %s · %d × %d pixels · goes with your next goal", picture.Name, picture.Width, picture.Height))
	}
	if msg.err != nil {
		for line := range strings.Lines(msg.err.Error()) {
			m.appendLine("[error] " + shortText(line))
		}
	}
	if msg.text == "" {
		return nil
	}
	m.input.InsertString(msg.text)
	return m.noteInputChange()
}

// pasteCommand attaches the copied pictures, or drops those that wait for the next goal.
func (m *Model) pasteCommand(arg string) tea.Cmd {
	verb, name, _ := strings.Cut(strings.TrimSpace(arg), " ")
	name = strings.TrimSpace(name)
	switch {
	case verb == "":
		return m.pastePictures()
	case verb != "drop":
		m.appendLine("usage: /paste, or /paste drop [name]")
	case len(m.attached) == 0:
		m.appendLine("no pictures wait for your next goal")
	case name == "":
		m.appendLine("[harness] dropped " + strings.Join(m.attachedNames(), ", "))
		m.attached = nil
	default:
		names := m.attachedNames()
		at := slices.Index(names, name)
		if at < 0 {
			m.appendLine("no picture named " + name + "\n" + strings.Join(names, "\n"))
			return nil
		}
		m.attached = slices.Delete(slices.Clone(m.attached), at, at+1)
		m.appendLine("[harness] dropped " + name)
	}
	return nil
}

func (m Model) attachedNames() []string {
	names := make([]string, len(m.attached))
	for i, picture := range m.attached {
		names[i] = picture.Name
	}
	return names
}

// sendAttached starts a goal with the pictures that wait for it. They stay if it does not
// start.
func (m *Model) sendAttached(text string) error {
	err := m.session.SendPictures(text, m.attached)
	if err == nil {
		m.attached = nil
	}
	return err
}

func (m Model) pasteHint() string {
	switch {
	case m.pasting > 0:
		return "reading the clipboard…"
	case len(m.attached) == 1:
		return "1 picture goes with your next goal · /paste drop"
	case len(m.attached) > 1:
		return fmt.Sprintf("%d pictures go with your next goal · /paste drop", len(m.attached))
	default:
		return ""
	}
}
