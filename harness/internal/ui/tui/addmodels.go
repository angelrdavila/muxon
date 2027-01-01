package tui

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// choiceRows is how many models of a link are shown at once.
const choiceRows = 12

// addingModels is the work of adding models to a provider. note says how far it is.
type addingModels struct {
	choice app.ProviderChoice
	cancel context.CancelFunc
	note   string
	events chan tea.Msg
	// model and epoch tell whether the user chose another model meanwhile.
	epoch int
	model string
}

type addingNote struct {
	from *addingModels
	text string
}

type modelsAdded struct {
	from  *addingModels
	added app.AddedModels
	err   error
}

// choosingModel lets the user pick one of the models that a link has.
type choosingModel struct {
	provider app.ProviderChoice
	from     *app.ModelChoices
	index    int
}

func newSourceInput() textinput.Model {
	in := textinput.New()
	in.Prompt = ""
	in.Placeholder = "https://… or a path"
	in.PlaceholderStyle = mutedStyle
	return in
}

// askSource asks where a model for c is.
func (m *Model) askSource(c app.ProviderChoice) tea.Cmd {
	m.pickerOpen = false
	m.addingTo = &c
	m.sourceInput.SetValue("")
	return m.sourceInput.Focus()
}

func (m Model) updateSource(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.addingTo = nil
		cmd := m.input.Focus()
		return m, cmd
	case "enter":
		source, choice := strings.TrimSpace(m.sourceInput.Value()), *m.addingTo
		if source == "" {
			return m, nil
		}
		m.addingTo = nil
		cmd := m.addModels(choice, source)
		return m, tea.Batch(m.input.Focus(), cmd)
	}
	var cmd tea.Cmd
	m.sourceInput, cmd = m.sourceInput.Update(msg)
	return m, cmd
}

func (m Model) sourceView() string {
	return accentStyle.Render("Add a model to "+m.addingTo.Title) + mutedStyle.Render("   enter add · esc cancel") + "\n" + m.sourceInput.View()
}

// addModels adds the models at source in the background, and then connects c.
func (m *Model) addModels(c app.ProviderChoice, source string) tea.Cmd {
	if m.adding != nil {
		m.appendLine("[error] muxon is still adding a model · /abort stops that")
		return nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	from := &addingModels{choice: c, cancel: cancel, note: "adding " + source + "…", events: make(chan tea.Msg, 1), epoch: m.modelEpoch, model: m.conn().Model}
	m.adding = from
	return tea.Batch(listen(from.events), func() tea.Msg {
		defer close(from.events)
		added, err := app.AddModels(ctx, c.ID, source, func(text string) {
			select {
			case from.events <- addingNote{from: from, text: text}:
			default:
			}
		})
		if ctx.Err() != nil {
			err = context.Canceled
		}
		return modelsAdded{from: from, added: added, err: err}
	})
}

// stopAdding ends the work of adding a model. It reports false if there is none.
func (m *Model) stopAdding() bool {
	if m.adding == nil {
		return false
	}
	m.adding.cancel()
	return true
}

// finishAdding tells what was added, and uses it unless the user went on with something else.
func (m *Model) finishAdding(msg modelsAdded) tea.Cmd {
	msg.from.cancel()
	if m.adding != msg.from {
		return nil
	}
	m.adding = nil
	if choices, ok := errors.AsType[*app.ModelChoices](msg.err); ok {
		m.choosing = &choosingModel{provider: msg.from.choice, from: choices}
		return nil
	}
	if errors.Is(msg.err, context.Canceled) {
		m.appendLine("[harness] stopped adding a model")
		return nil
	}
	if msg.err != nil {
		m.appendLine("[error] could not add a model: " + msg.err.Error())
		return nil
	}
	choice, ok := app.FindProvider(msg.from.choice.ID)
	busy := m.session.Running() || m.connecting != "" || m.modelEpoch != msg.from.epoch || m.conn().Model != msg.from.model
	if !ok || busy {
		m.appendLine("[harness] " + msg.added.String() + " To use it: /providers " + msg.from.choice.ID)
		return nil
	}
	m.appendLine("[harness] " + msg.added.String())
	return m.connectModel(choice, "", msg.added.Only())
}

func (m Model) updateChoosing(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	n := len(m.choosing.from.Choices)
	next := *m.choosing
	switch msg.String() {
	case "esc", "ctrl+c", "q":
		m.choosing = nil
		return m, nil
	case "up", "k", "shift+tab":
		next.index = (next.index + n - 1) % n
	case "down", "j", "tab":
		next.index = (next.index + 1) % n
	case "enter":
		m.choosing = nil
		cmd := m.addModels(next.provider, next.from.Choices[next.index].Source)
		return m, cmd
	}
	m.choosing = &next
	return m, nil
}

func (m Model) choosingView() string {
	all := m.choosing.from.Choices
	limit := max(min(choiceRows, m.viewport.Height-8), 1)
	start, selected := sliceWindow(len(all), m.choosing.index, limit)
	rows := []string{textStyle.Bold(true).Render("Choose a model"), ""}
	for i, c := range all[start:min(start+limit, len(all))] {
		if i == selected {
			rows = append(rows, accentStyle.Render("› ")+accentStyle.Bold(true).Render(app.ChoiceText(c)))
		} else {
			rows = append(rows, "  "+textStyle.Render(app.ChoiceText(c)))
		}
	}
	hint := fmt.Sprintf("%d models · a larger file answers better and needs more memory", len(all))
	rows = append(rows, "", mutedStyle.Render(hint), mutedStyle.Render("↑↓ select · enter download · esc close"))
	return lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorAccent).Padding(1, 3).Render(strings.Join(rows, "\n"))
}
