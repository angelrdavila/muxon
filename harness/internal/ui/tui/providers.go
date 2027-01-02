package tui

import (
	"context"
	"fmt"
	"strings"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

type providerConnected struct {
	choice app.ProviderChoice
	conn   app.Connection
	err    error
	// chosen is set when the user picked the provider, and not muxon.
	chosen bool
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
	if name, source, found := strings.Cut(rest, " "); !ok && found {
		if c, known := app.FindProvider(name); known && c.RunsFiles() {
			return m.addModels(c, source)
		}
	}
	if !ok {
		m.appendLine("[error] unknown provider " + rest + " · try /providers")
		return nil
	}
	return m.selectProvider(choice)
}

func (m *Model) selectProvider(c app.ProviderChoice) tea.Cmd {
	m.pickerOpen = false
	if m.wanted.ProviderID != c.ID {
		m.wanted = app.ModelOption{}
	}
	if !c.Ready() {
		m.awaitingKey = c.ID
		m.keyInput.SetValue("")
		return m.keyInput.Focus()
	}
	connect := m.beginConnect(c, "")
	if connect == nil {
		return nil
	}
	return func() tea.Msg {
		msg := connect()
		if connected, ok := msg.(providerConnected); ok {
			connected.chosen = true
			return connected
		}
		return msg
	}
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
	case "s":
		if c := choices[m.pickerIndex]; c.CanSignIn() {
			cmd := m.beginSignIn(c)
			return m, cmd
		}
		return m, nil
	case "a":
		if c := choices[m.pickerIndex]; c.RunsFiles() {
			cmd := m.askSource(c)
			return m, cmd
		}
		return m, nil
	}
	if c, ok := app.FindProvider(msg.String()); ok {
		cmd := m.selectProvider(c)
		return m, cmd
	}
	return m, nil
}

func (m Model) pickerView() string {
	rows := []string{textStyle.Bold(true).Render("Connect a provider"), ""}
	hint := "↑↓ select · enter connect · esc close"
	for i, c := range app.ProviderChoices() {
		cursor := "  "
		title := textStyle.Render(c.Title)
		if i == m.pickerIndex {
			cursor = accentStyle.Render("› ")
			title = accentStyle.Bold(true).Render(c.Title)
			if c.CanSignIn() {
				hint = "↑↓ select · enter connect · s sign in · esc close"
			}
			if c.RunsFiles() {
				hint = "↑↓ select · enter connect · a add a model · esc close"
			}
		}
		status := mutedStyle.Render("needs key")
		switch {
		case c.Local:
			status = successStyle.Render("free, no key")
		case c.SignedIn():
			status = successStyle.Render("signed in")
		case c.Key() != "":
			status = successStyle.Render("key found")
		case c.CanSignIn():
			status = mutedStyle.Render("sign in or key")
		}
		rows = append(rows, fmt.Sprintf("%s%s  %s  %s", cursor, padRight(title, 14), mutedStyle.Render(padRight(modelLabel(c), 16)), status))
	}
	rows = append(rows, "", mutedStyle.Render(hint))
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorAccent).
		Padding(1, 3).
		Render(strings.Join(rows, "\n"))
}

// beginConnect connects c in the background, with what muxon has for it if secret is
// empty. [providerConnected] brings the result.
func (m *Model) beginConnect(c app.ProviderChoice, secret string) tea.Cmd {
	model := ""
	if m.wanted.ProviderID == c.ID {
		model = m.wanted.Name
	}
	return m.connectModel(c, secret, model)
}

// connectModel is beginConnect with a model to use. An empty one lets muxon choose.
func (m *Model) connectModel(c app.ProviderChoice, secret, model string) tea.Cmd {
	m.awaitingKey = ""
	m.keyInput.SetValue("")
	if secret == "" && !c.Ready() {
		m.appendLine("[error] an API key is required for " + c.Title)
		return nil
	}
	m.connecting = c.Title
	opt := app.ConnectOptions{Manifest: m.conn().Manifest, SessionID: m.opt.SessionID, Version: displayVersion(m.opt.Version), Incognito: m.session.Incognito(), Model: model}
	return func() tea.Msg {
		conn, err := app.Connect(context.Background(), c, secret, opt)
		return providerConnected{choice: c, conn: conn, err: err}
	}
}

func (m *Model) finishConnect(msg providerConnected) {
	m.connecting, m.wanted = "", app.ModelOption{}
	if msg.err != nil {
		m.appendLine("[error] could not connect to " + msg.choice.Title + ": " + msg.err.Error())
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
	m.otherModels, m.othersLoading, m.othersAsked, m.othersNote = nil, false, false, ""
	m.modelPicker = false
	m.appendLine("[connected] " + msg.choice.Title + " · " + m.conn().Model)
}

// autoConnect reconnects the provider saved by the last session when it is ready.
func (m *Model) autoConnect(id string) tea.Cmd {
	c, ok := app.FindProvider(id)
	if !ok || !c.Ready() {
		return nil
	}
	return m.beginConnect(c, "")
}
