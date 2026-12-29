package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

type providerConnected struct {
	title string
	conn  app.Connection
	err   error
}

func modelLabel(c app.ProviderChoice) string {
	if c.Local {
		return "local models"
	}
	return c.Model.Model
}

func (m *Model) providersCommand(rest string) tea.Cmd {
	rest = strings.TrimSpace(rest)
	if rest == "" {
		m.pickerOpen = true
		m.pickerIndex = 0
		return nil
	}
	choice, ok := app.FindProvider(rest)
	if !ok {
		m.appendLine("[error] unknown provider " + rest + " · try /providers")
		return nil
	}
	return m.selectProvider(choice)
}

func (m *Model) selectProvider(c app.ProviderChoice) tea.Cmd {
	m.pickerOpen = false
	secret := c.Key()
	if secret == "" && !c.Local {
		m.awaitingKey = c.ID
		m.keyInput.SetValue("")
		return m.keyInput.Focus()
	}
	return m.beginConnect(c, secret)
}

func (m Model) updatePicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	choices := app.ProviderChoices()
	switch msg.String() {
	case "esc", "ctrl+c", "q":
		m.pickerOpen = false
		return m, nil
	case "up", "k", "shift+tab":
		m.pickerIndex = (m.pickerIndex + len(choices) - 1) % len(choices)
		return m, nil
	case "down", "j", "tab":
		m.pickerIndex = (m.pickerIndex + 1) % len(choices)
		return m, nil
	case "enter":
		cmd := m.selectProvider(choices[m.pickerIndex])
		return m, cmd
	}
	if c, ok := app.FindProvider(msg.String()); ok {
		cmd := m.selectProvider(c)
		return m, cmd
	}
	return m, nil
}

func (m Model) pickerView() string {
	rows := []string{textStyle.Bold(true).Render("Connect a provider"), ""}
	for i, c := range app.ProviderChoices() {
		cursor := "  "
		title := textStyle.Render(c.Title)
		if i == m.pickerIndex {
			cursor = accentStyle.Render("› ")
			title = accentStyle.Bold(true).Render(c.Title)
		}
		status := mutedStyle.Render("needs key")
		switch {
		case c.Local:
			status = successStyle.Render("free, no key")
		case c.Key() != "":
			status = successStyle.Render("key found")
		}
		rows = append(rows, fmt.Sprintf("%s%s  %s  %s", cursor, padRight(title, 14), mutedStyle.Render(padRight(modelLabel(c), 16)), status))
	}
	rows = append(rows, "", mutedStyle.Render("↑↓ select · enter connect · esc close"))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorAccent).
		Padding(1, 3).
		Render(strings.Join(rows, "\n"))
}

// beginConnect connects c in the background. [providerConnected] brings the result.
func (m *Model) beginConnect(c app.ProviderChoice, secret string) tea.Cmd {
	m.awaitingKey = ""
	m.keyInput.SetValue("")
	if secret == "" && !c.Local {
		m.appendLine("[error] an API key is required for " + c.Title)
		return nil
	}
	m.connecting = c.Title
	opt := app.ConnectOptions{Manifest: m.conn().Manifest, SessionID: m.opt.SessionID, Version: displayVersion(m.opt.Version)}
	return func() tea.Msg {
		conn, err := app.Connect(context.Background(), c, secret, opt)
		return providerConnected{title: c.Title, conn: conn, err: err}
	}
}

func (m *Model) finishConnect(msg providerConnected) {
	m.connecting = ""
	if msg.err != nil {
		m.appendLine("[error] could not connect to " + msg.title + ": " + msg.err.Error())
		return
	}
	m.session.CancelEscalation()
	m.session.SetConnection(msg.conn)
	m.modelEpoch++
	m.modelsLoading = false
	m.modelsAuthoritative = false
	m.modelChoices = nil
	m.modelsNonChat = nil
	m.modelsUnknownKind = 0
	m.modelPicker = false
	m.appendLine("[connected] " + msg.title + " · " + m.conn().Model)
}

// autoConnect reconnects the provider saved by the last session when its key is available.
func (m *Model) autoConnect(id string) tea.Cmd {
	c, ok := app.FindProvider(id)
	if !ok || !c.Ready() {
		return nil
	}
	return m.beginConnect(c, c.Key())
}
