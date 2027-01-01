package devmenu

import (
	"fmt"
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/eval"
)

const (
	chromeLines    = 8
	minVisibleRows = 3
	promptWidth    = 48
)

var (
	accentStyle = lipgloss.NewStyle().Foreground(lipgloss.Color("#FAB283"))
	mutedStyle  = lipgloss.NewStyle().Foreground(lipgloss.Color("#808080"))
	warnStyle   = lipgloss.NewStyle().Foreground(lipgloss.Color("#F5A742"))
)

// View implements tea.Model.
func (m menu) View() string {
	var title, body string
	help := "↑/↓ move · enter select · esc back · ctrl+c quit"
	switch m.step {
	case stepCommand:
		title = "What do you want to run?"
		body = m.rows([]string{
			"Small checks   one section of muxon at a time, cheap",
			"Full tasks     whole coding jobs, slow and more expensive",
		})
	case stepProvider:
		title = "Which provider?"
		body = m.rows(m.providerRows())
	case stepModel:
		title = "Which " + m.provider().Name + " model?"
		body = m.rows(m.modelRows()) +
			mutedStyle.Render("For another model, use: muxdev evals run --help") + "\n"
	case stepTasks:
		title = fmt.Sprintf("Which ones? %d of %d selected", m.pickedCount(), len(m.picked))
		body = m.rows(m.taskRows())
		help = "↑/↓ move · space toggle · tab next group · a all/none · enter continue · esc back"
	case stepLimits:
		title = "How much should it run?"
		body = "Trials of each    " + m.trials.View() + "\n" +
			"Budget in USD     " + m.budget.View() + mutedStyle.Render("  0 means no limit") + "\n"
		help = "tab switch field · enter continue · esc back"
	case stepConfirm:
		title = "Start this run?"
		body = m.summary()
		help = "enter start · esc back · ctrl+c quit"
	}
	out := accentStyle.Bold(true).Render("muxdev") + "\n\n" + title + "\n\n" + body + "\n"
	if m.notice != "" {
		out += warnStyle.Render(m.notice) + "\n"
	}
	return out + mutedStyle.Render(help) + "\n"
}

func (m menu) rows(lines []string) string {
	cursor := m.cursors[m.step]
	start, end := visibleRange(cursor, len(lines), m.height)
	var b strings.Builder
	for i := start; i < end; i++ {
		if i == cursor {
			b.WriteString(accentStyle.Render("› "+lines[i]) + "\n")
			continue
		}
		b.WriteString("  " + lines[i] + "\n")
	}
	return b.String()
}

func visibleRange(cursor, total, height int) (int, int) {
	size := max(minVisibleRows, height-chromeLines)
	if height == 0 || total <= size {
		return 0, total
	}
	start := max(0, min(cursor-size/2, total-size))
	return start, start + size
}

func (m menu) providerRows() []string {
	var lines []string
	for _, p := range m.opts.Providers {
		status := "key found"
		switch {
		case p.KeyEnv == "":
			status = "local models, free"
		case !p.KeyFound:
			status = "no key: set " + p.KeyEnv
		}
		lines = append(lines, fmt.Sprintf("%-12s %s", p.Name, status))
	}
	return lines
}

func (m menu) modelRows() []string {
	var lines []string
	for _, model := range m.provider().Models {
		if model.Free {
			lines = append(lines, fmt.Sprintf("%-20s free", model.ID))
			continue
		}
		lines = append(lines, fmt.Sprintf("%-20s $%.2f in / $%.2f out per 1M tokens", model.ID, model.InputPerM, model.OutputPerM))
	}
	return lines
}

func (m menu) taskRows() []string {
	var lines []string
	for i, task := range m.tasks() {
		mark := " "
		if m.picked[i] {
			mark = "x"
		}
		if m.checks() {
			lines = append(lines, fmt.Sprintf("[%s] %-32s %s", mark, task.Task.ID, shorten(task.Task.Prompt)))
			continue
		}
		lines = append(lines, fmt.Sprintf("[%s] %-22s %-16s %s", mark, task.Task.ID, areaList(task.Task.Areas), shorten(task.Task.Prompt)))
	}
	return lines
}

func areaList(areas []eval.Area) string {
	names := make([]string, 0, len(areas))
	for _, area := range areas {
		names = append(names, string(area))
	}
	return strings.Join(names, ", ")
}

func shorten(text string) string {
	runes := []rune(strings.Join(strings.Fields(text), " "))
	if len(runes) <= promptWidth {
		return string(runes)
	}
	return string(runes[:promptWidth-1]) + "…"
}

func (m menu) summary() string {
	sel, err := m.selection()
	if err != nil {
		return err.Error() + "\n"
	}
	budget := fmt.Sprintf("$%.2f", sel.BudgetUSD)
	if sel.BudgetUSD == 0 {
		budget = "no limit"
	}
	tasks, kind := m.pickedCount(), "tasks"
	if sel.Checks {
		kind = "checks"
	}
	return fmt.Sprintf("Provider  %s\nModel     %s\nTrials    %d (%d %s × %d)\nBudget    %s\n\n",
		sel.Provider, sel.Model, tasks*sel.Trials, tasks, kind, sel.Trials, budget) +
		warnStyle.Render("The model edits and runs code on this machine without a sandbox.") + "\n"
}
