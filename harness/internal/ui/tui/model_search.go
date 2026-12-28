package tui

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"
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

func searchTerms(query string) []string {
	return strings.Fields(strings.ToLower(query))
}

func containsAll(text string, terms []string) bool {
	for _, term := range terms {
		if !strings.Contains(text, term) {
			return false
		}
	}
	return true
}

// filterModels returns the choices whose id and provider name together contain every term of query.
// An exact id comes first, then ids that contain every term, then matches that need the provider name.
func (m Model) filterModels(query string) []string {
	terms := searchTerms(query)
	if len(terms) == 0 {
		return m.modelChoices
	}
	exact := strings.TrimSpace(query)
	providerText := strings.ToLower(" " + m.providerTitle() + " " + m.opt.ProviderID)
	var first, byID, byProvider []string
	for _, name := range m.modelChoices {
		id := strings.ToLower(name)
		switch {
		case strings.EqualFold(name, exact):
			first = append(first, name)
		case containsAll(id, terms):
			byID = append(byID, name)
		case containsAll(id+providerText, terms):
			byProvider = append(byProvider, name)
		}
	}
	return append(append(first, byID...), byProvider...)
}

func (m Model) providerTitle() string {
	if m.choice.Title != "" {
		return m.choice.Title
	}
	if c, ok := choiceByArg(m.opt.ProviderID); ok {
		return c.Title
	}
	return m.opt.ProviderID
}

// modelPrice describes the manifest's price for a model on the connected provider.
// It is empty when the manifest has no price.
func (m Model) modelPrice(name string) string {
	if m.opt.Manifest == nil {
		return ""
	}
	for _, md := range m.opt.Manifest.Models {
		if md.Provider != m.opt.ProviderID || md.Model != name {
			continue
		}
		if md.Free {
			return "free"
		}
		if md.InputPerM > 0 || md.OutputPerM > 0 {
			return fmt.Sprintf("$%.2f in / $%.2f out per 1M", md.InputPerM, md.OutputPerM)
		}
	}
	return ""
}

func (m Model) nonChatKind(name string) string {
	for _, info := range m.modelsNonChat {
		if strings.EqualFold(info.ID, name) {
			return info.Kind
		}
	}
	return ""
}

func (m Model) modelRows(names []string) []suggestion {
	rows := make([]suggestion, len(names))
	for i, name := range names {
		var notes []string
		if name == m.opt.WorkerModel {
			notes = append(notes, "current")
		}
		if price := m.modelPrice(name); price != "" {
			notes = append(notes, price)
		}
		rows[i] = suggestion{label: name, desc: strings.Join(notes, " · "), insert: "/model " + name}
	}
	return rows
}

func (m Model) noModelSuggestions() bool {
	if len(m.modelChoices) == 0 || m.completeDismissed {
		return false
	}
	list, ok := m.modelSuggestions(m.input.Value())
	return ok && len(list) == 0
}

func (m *Model) openModelPicker() tea.Cmd {
	m.modelPicker = true
	m.modelSearch.Reset()
	m.resetModelIndex()
	load := m.loadModels()
	m.layout()
	return tea.Batch(m.modelSearch.Focus(), load)
}

// resetModelIndex selects the best match, or the current model when there is no query.
func (m *Model) resetModelIndex() {
	m.modelPickerIndex = 0
	if len(searchTerms(m.modelSearch.Value())) > 0 {
		return
	}
	for i, name := range m.modelChoices {
		if name == m.opt.WorkerModel {
			m.modelPickerIndex = i
			return
		}
	}
}

func (m Model) updateModelPicker(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	names := m.filterModels(m.modelSearch.Value())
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
		if len(names) > 0 {
			m.modelPickerIndex = (m.modelPickerIndex + len(names) - 1) % len(names)
		}
		return m, nil
	case "down", "ctrl+n", "tab":
		if len(names) > 0 {
			m.modelPickerIndex = (m.modelPickerIndex + 1) % len(names)
		}
		return m, nil
	case "enter":
		if !m.modelsLoading && m.modelPickerIndex < len(names) {
			m.selectModel(names[m.modelPickerIndex])
		}
		return m, nil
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
		return "↑↓ select · enter switch · esc clear search"
	}
	return "↑↓ select · enter switch · esc close"
}

// modelPickerWidth is the text width inside the picker. It follows the whole list, not the matches,
// so the box keeps its size while the user types.
func (m Model) modelPickerWidth() int {
	nameWidth, descWidth := 0, 0
	for _, row := range m.modelRows(m.modelChoices) {
		nameWidth = max(nameWidth, lipgloss.Width(row.label))
		descWidth = max(descWidth, lipgloss.Width(row.desc))
	}
	return min(max(nameWidth+descWidth+4, pickerMinWidth), m.contentWidth()-pickerFrameColumns)
}

func (m Model) modelCount(matches int) string {
	parts := []string{fmt.Sprintf("%d of %d", matches, len(m.modelChoices))}
	if n := len(m.modelsNonChat); n > 0 {
		parts = append(parts, fmt.Sprintf("%d non-chat hidden", n))
	}
	if m.modelsUnknownKind > 0 {
		parts = append(parts, fmt.Sprintf("%d of unknown type", m.modelsUnknownKind))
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
	limit = max(min(limit, len(m.modelChoices)), 1)

	list := m.modelListView(width, limit)
	count := mutedStyle.Render(truncateRight(m.modelCount(len(m.filterModels(m.modelSearch.Value()))), width))
	if compact {
		return strings.Join([]string{padRight(m.modelSearch.View(), width), list, padRight(count, width)}, "\n")
	}
	title := textStyle.Bold(true).Render(truncateRight("Switch model · "+m.providerTitle(), width))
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
	names := m.filterModels(m.modelSearch.Value())
	switch {
	case m.modelsLoading && len(m.modelChoices) == 0:
		lines = append(lines, mutedStyle.Render("Loading models…"))
	case len(m.modelChoices) == 0:
		lines = append(lines, warnStyle.Render("No chat models returned"))
	case len(names) == 0:
		query := strings.TrimSpace(m.modelSearch.Value())
		lines = append(lines, warnStyle.Render(truncateRight("No models match \""+query+"\"", width)))
	default:
		start, selected := sliceWindow(len(names), m.modelPickerIndex, limit)
		rows := m.modelRows(names[start:min(start+limit, len(names))])
		nameWidth := 0
		for _, name := range m.modelChoices {
			nameWidth = max(nameWidth, lipgloss.Width(name))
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
