package tui

import (
	"context"
	"errors"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// dictationKey starts to listen, and ends it.
const dictationKey = "ctrl+r"

// dictationPhase is what muxon does for the dictation of the user.
type dictationPhase int

const (
	notDictating dictationPhase = iota
	listening
	writingDown
	settingUp
)

// dictating is the work of one dictation, or of getting the speech model.
type dictating struct {
	phase  dictationPhase
	note   string
	cancel context.CancelFunc
	events chan tea.Msg
}

type dictationOffered struct {
	text string
	err  error
}

type dictationNote struct {
	from *dictating
	text string
}

type dictationReady struct {
	from *dictating
	err  error
}

// dictationEnded tells that a recording ended, which may have been on its own.
type dictationEnded struct{ from *dictating }

type dictated struct {
	from *dictating
	said string
	err  error
}

func (m Model) dictationPhase() dictationPhase {
	if m.dictating == nil {
		return notDictating
	}
	return m.dictating.phase
}

func (m *Model) dictateCommand(arg string) tea.Cmd {
	switch arg {
	case "":
		return m.dictate()
	case "download":
		return m.setUpDictation()
	}
	m.appendLine("usage: /dictate, or /dictate download")
	return nil
}

// dictate starts to listen, or writes down what the user said since.
func (m *Model) dictate() tea.Cmd {
	switch m.dictationPhase() {
	case listening:
		return m.writeDown()
	case writingDown, settingUp:
		m.appendLine("[harness] " + m.dictating.note)
		return nil
	}
	ended, err := m.dictation.Begin()
	if errors.Is(err, app.ErrNoSpeechModel) {
		d := m.dictation
		return func() tea.Msg {
			text, err := d.Offer(context.Background())
			return dictationOffered{text, err}
		}
	}
	if err != nil {
		m.appendLine("[error] " + shortError(err))
		return nil
	}
	from := &dictating{phase: listening}
	m.dictating = from
	return func() tea.Msg {
		<-ended
		return dictationEnded{from}
	}
}

func (m *Model) writeDown() tea.Cmd {
	ctx, cancel := context.WithCancel(context.Background())
	from := &dictating{phase: writingDown, note: "writing down what you said…", cancel: cancel}
	m.dictating = from
	d := m.dictation
	return func() tea.Msg {
		said, err := d.Finish(ctx)
		return dictated{from, said, err}
	}
}

// stopDictating forgets what the user said, or stops getting the speech model. It reports
// false if there is nothing to stop.
func (m *Model) stopDictating() bool {
	switch m.dictationPhase() {
	case notDictating:
		return false
	case listening:
		m.dictation.Cancel()
		m.dictating = nil
		m.appendLine("[harness] stopped listening")
	default:
		m.dictating.cancel()
	}
	return true
}

func (m *Model) setUpDictation() tea.Cmd {
	if phase := m.dictationPhase(); phase != notDictating {
		m.appendLine("[error] dictation is busy · try again in a moment")
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	from := &dictating{phase: settingUp, note: "getting the speech model…", cancel: cancel, events: make(chan tea.Msg, 1)}
	m.dictating = from
	d := m.dictation
	return tea.Batch(listen(from.events), func() tea.Msg {
		defer close(from.events)
		err := d.SetUp(ctx, func(text string) {
			select {
			case from.events <- dictationNote{from, text}:
			default:
			}
		})
		if ctx.Err() != nil {
			err = context.Canceled
		}
		return dictationReady{from, err}
	})
}

// updateDictation shows what came of the work for a dictation.
func (m *Model) updateDictation(msg tea.Msg) tea.Cmd {
	switch msg := msg.(type) {
	case dictationOffered:
		if msg.err != nil {
			m.appendLine("[error] " + shortError(msg.err))
			return nil
		}
		m.appendLine("[harness] " + msg.text + " Type /dictate download to do that.")
	case dictationNote:
		msg.from.note = msg.text
		return listen(msg.from.events)
	case dictationEnded:
		if m.dictating == msg.from {
			return m.writeDown()
		}
	case dictationReady:
		m.endDictation(msg.from)
		switch {
		case errors.Is(msg.err, context.Canceled):
			m.appendLine("[harness] stopped getting the speech model")
		case msg.err != nil:
			m.appendLine("[error] " + shortError(msg.err))
		default:
			m.appendLine("[harness] dictation is ready · press " + dictationKey + " and speak")
		}
	case dictated:
		m.endDictation(msg.from)
		if errors.Is(msg.err, context.Canceled) {
			m.appendLine("[harness] stopped writing down what you said")
			return nil
		}
		if msg.err != nil {
			m.appendLine("[error] " + shortError(msg.err))
			return nil
		}
		m.input.SetValue(app.AddSaid(m.input.Value(), msg.said))
		return m.noteInputChange()
	}
	return nil
}

func (m *Model) endDictation(from *dictating) {
	from.cancel()
	if m.dictating == from {
		m.dictating = nil
	}
}

// dictationPress handles the keys for a dictation. It reports false for other keys.
func (m *Model) dictationPress(key string) (tea.Cmd, bool) {
	switch {
	case key == dictationKey, key == "enter" && m.dictationPhase() == listening:
		return m.dictate(), true
	case key == "esc" && (m.dictationPhase() == listening || m.dictationPhase() == writingDown):
		m.stopDictating()
		return nil, true
	}
	return nil, false
}

func (m Model) dictationView() string {
	note, keys := "", ""
	switch m.dictationPhase() {
	case notDictating:
		return ""
	case listening:
		note, keys = "listening…", "   "+dictationKey+" or enter write it down · esc cancel"
	case writingDown:
		note, keys = m.dictating.note, "   esc cancel"
	case settingUp:
		note, keys = m.dictating.note, "   /abort stop"
	}
	return accentStyle.Render("● ") + textStyle.Render(truncateRight(note, m.contentWidth()-len(keys)-2)) + mutedStyle.Render(keys)
}
