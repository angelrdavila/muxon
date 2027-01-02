package tui

import (
	"fmt"
	"slices"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	pickerBorderLines  = 2
	pickerFrameLines   = pickerBorderLines + 6
	pickerFrameColumns = 8
	pickerMinRows      = 3
	pickerMinWidth     = 44
)

func newModelSearch() textinput.Model {
	search := textinput.New()
	search.Prompt = "Search: "
	search.PromptStyle = accentStyle
	search.TextStyle = textStyle
	search.Placeholder = "type to filter"
	search.PlaceholderStyle = mutedStyle
	return search
}

// filterModels returns the choices of the provider in use that match query, best first.
func (m Model) filterModels(query string) []string {
	return m.conn().FilterModels(m.modelChoices, query)
}

// modelOptions are the models of all providers, those of the one in use first.
func (m Model) modelOptions() []app.ModelOption {
	conn := m.conn()
	options := conn.Options(m.modelChoices)
	title := conn.ProviderTitle()
	for i := range options {
		options[i].Provider = title
	}
	return append(options, m.otherModels...)
}

// filterOptions returns the models of all providers that match query, best first.
func (m Model) filterOptions(query string) []app.ModelOption {
	return app.FilterOptions(m.modelOptions(), query, app.UsualOrder)
}

// pickerOptions returns the models that the picker shows, in the order that the user chose.
func (m Model) pickerOptions() []app.ModelOption {
	return app.FilterOptions(m.modelOptions(), m.modelSearch.Value(), m.modelOrder)
}

// pickedOption returns the model that the picker is at, and whether to stay there when the list
// changes. In the usual order the first one is the model in use or the best match.
func (m Model) pickedOption() (app.ModelOption, bool) {
	options := m.pickerOptions()
	first := m.modelPickerIndex <= 0 && !m.modelOrder.Sorts()
	if !m.modelPicker || first || m.modelPickerIndex >= len(options) {
		return app.ModelOption{}, false
	}
	return options[m.modelPickerIndex], true
}

// restoreOption goes back to a model after the list changed.
func (m *Model) restoreOption(at app.ModelOption) {
	options := m.pickerOptions()
	m.modelPickerIndex = max(0, slices.IndexFunc(options, func(o app.ModelOption) bool { return o.ID() == at.ID() }))
}

func (m Model) nonChatKind(name string) string {
	for _, info := range m.modelsNonChat {
		if strings.EqualFold(info.ID, name) {
			return info.Kind
		}
	}
	return ""
}

func (m Model) modelRows(options []app.ModelOption) []suggestion {
	rows := make([]suggestion, len(options))
	for i, option := range options {
		ref := option.Name
		var notes []string
		if option.InUse {
			notes = append(notes, "current")
		}
		if option.ProviderID != m.conn().ProviderID {
			ref = option.Ref()
			if slices.Contains(m.modelChoices, ref) {
				ref = option.ProviderID + " " + option.Name
			}
			notes = append(notes, option.Provider)
		}
		if note := option.Note(); note != "" {
			notes = append(notes, note)
		}
		rows[i] = suggestion{label: option.Text(), desc: strings.Join(notes, " · "), insert: "/model " + ref}
	}
	return rows
}

func (m Model) noModelSuggestions() bool {
	if len(m.modelChoices)+len(m.otherModels) == 0 || m.completeDismissed {
		return false
	}
	list, ok := m.modelSuggestions(m.input.Value())
	return ok && len(list) == 0
}

func (m *Model) openModelPicker() tea.Cmd {
	m.modelPicker = true
	m.modelSearch.Reset()
	m.resetModelIndex()
	load, others := m.loadModels(), m.loadOthers()
	m.layout()
	return tea.Batch(m.modelSearch.Focus(), load, others)
}

// resetModelIndex selects the best match, or the current model when there is no query.
func (m *Model) resetModelIndex() {
	m.modelPickerIndex = 0
	if strings.TrimSpace(m.modelSearch.Value()) != "" {
		return
	}
	m.modelPickerIndex = max(0, slices.IndexFunc(m.pickerOptions(), func(o app.ModelOption) bool { return o.InUse }))
}

func (m Model) updateModelPicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	options := m.pickerOptions()
	switch msg.String() {
	case "ctrl+c":
		m.modelPicker = false
		return m, nil
	case "esc":
		if m.modelSearch.Value() == "" {
			m.modelPicker = false
			return m, nil
		}
		m.modelSearch.Reset()
		m.resetModelIndex()
		return m, nil
	case "up", "ctrl+p", "shift+tab":
		if len(options) > 0 {
			m.modelPickerIndex = (m.modelPickerIndex + len(options) - 1) % len(options)
		}
		return m, nil
	case "down", "ctrl+n", "tab":
		if len(options) > 0 {
			m.modelPickerIndex = (m.modelPickerIndex + 1) % len(options)
		}
		return m, nil
	case "ctrl+s":
		m.modelOrder, m.modelPickerIndex = m.modelOrder.Next(), 0
		return m, nil
	case "enter":
		if m.modelPickerIndex >= len(options) {
			return m, nil
		}
		picked := options[m.modelPickerIndex]
		if m.modelsLoading && picked.ProviderID == m.conn().ProviderID {
			return m, nil
		}
		cmd := m.pickOption(picked)
		return m, cmd
	}
	prev := m.modelSearch.Value()
	var cmd tea.Cmd
	m.modelSearch, cmd = m.modelSearch.Update(msg)
	if m.modelSearch.Value() != prev {
		m.resetModelIndex()
	}
	return m, cmd
}

func (m Model) modelPickerHint() string {
	if m.modelSearch.Value() != "" {
		return "↑↓ select · enter switch · ctrl+s sort · esc clear search"
	}
	return "↑↓ select · enter switch · ctrl+s sort · esc close"
}

// modelPickerWidth is the text width inside the picker. It follows the whole list, not the matches,
// so the box keeps its size while the user types.
func (m Model) modelPickerWidth() int {
	nameWidth, descWidth := 0, 0
	for _, row := range m.modelRows(m.modelOptions()) {
		nameWidth = max(nameWidth, lipgloss.Width(row.label))
		descWidth = max(descWidth, lipgloss.Width(row.desc))
	}
	all := len(m.modelChoices) + len(m.otherModels)
	return min(max(nameWidth+descWidth+4, lipgloss.Width(m.modelCount(all)), pickerMinWidth), m.contentWidth()-pickerFrameColumns)
}

func (m Model) modelCount(matches int) string {
	parts := []string{fmt.Sprintf("%d of %d", matches, len(m.modelChoices)+len(m.otherModels))}
	if m.modelOrder.Sorts() {
		parts = append(parts, strings.ToLower(m.modelOrder.Label()))
	}
	if n := len(m.modelsNonChat); n > 0 {
		parts = append(parts, fmt.Sprintf("%d non-chat hidden", n))
	}
	if m.modelsUnknownKind > 0 {
		parts = append(parts, fmt.Sprintf("%d of unknown type", m.modelsUnknownKind))
	}
	if m.othersLoading {
		parts = append(parts, "asking the other providers…")
	}
	if m.othersNote != "" {
		parts = append(parts, m.othersNote)
	}
	return strings.Join(parts, " · ")
}

// modelPickerView draws the picker in the transcript area. A short terminal gets the search line,
// the list, and the count, without the title and border.
func (m Model) modelPickerView() string {
	height := m.viewport.Height
	width := m.modelPickerWidth()
	compact := height < pickerFrameLines+pickerMinRows
	limit := height - pickerFrameLines
	if compact {
		limit = height - 2
	}
	limit = max(min(limit, len(m.modelChoices)+len(m.otherModels)), 1)

	list := m.modelListView(width, limit)
	count := mutedStyle.Render(truncateRight(m.modelCount(len(m.pickerOptions())), width))
	if compact {
		return strings.Join([]string{padRight(m.modelSearch.View(), width), list, padRight(count, width)}, "\n")
	}
	name := "Switch model"
	if m.conn().Provider != nil {
		name += " · " + m.conn().ProviderTitle()
	}
	title := textStyle.Bold(true).Render(truncateRight(name, width))
	body := strings.Join([]string{title, "", m.modelSearch.View(), "", list, "", count}, "\n")
	return lipgloss.NewStyle().
		Border(lipgloss.RoundedBorder()).
		BorderForeground(colorAccent).
		Padding(0, 3).
		Render(body)
}

// modelListView draws exactly limit lines, with the selected match among them.
func (m Model) modelListView(width, limit int) string {
	lines := make([]string, 0, limit)
	options := m.pickerOptions()
	all := m.modelOptions()
	switch {
	case (m.modelsLoading || m.othersLoading) && len(all) == 0:
		lines = append(lines, mutedStyle.Render("Loading models…"))
	case len(all) == 0:
		lines = append(lines, warnStyle.Render("No chat models returned"))
	case len(options) == 0:
		query := strings.TrimSpace(m.modelSearch.Value())
		lines = append(lines, warnStyle.Render(truncateRight("No models match \""+query+"\"", width)))
	default:
		start, selected := sliceWindow(len(options), m.modelPickerIndex, limit)
		rows := m.modelRows(options[start:min(start+limit, len(options))])
		nameWidth := 0
		for _, option := range all {
			nameWidth = max(nameWidth, lipgloss.Width(option.Name))
		}
		if width > pickerMinWidth {
			nameWidth = min(nameWidth, width*3/5)
		}
		for i, row := range rows {
			lines = append(lines, suggestionRow(row, i == selected, nameWidth, width))
		}
	}
	for len(lines) < limit {
		lines = append(lines, "")
	}
	for i := range lines {
		lines[i] = padRight(lines[i], width)
	}
	return strings.Join(lines, "\n")
}
