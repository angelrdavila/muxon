package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
)

const stopPrefix = "stop "

func (m *Model) processesCommand(arg string) {
	arg = strings.TrimSpace(arg)
	name, stop := strings.CutPrefix(arg, stopPrefix)
	switch {
	case arg == "":
		m.appendLine(m.processesText())
	case !stop:
		m.appendLine("usage: /processes [stop <name>]")
	default:
		name = strings.TrimSpace(name)
		if err := m.session.StopProcess(name); err != nil {
			m.appendLine("[error] " + shortError(err))
			return
		}
		m.appendLine("[harness] stopping " + name)
	}
}

func (m *Model) processesText() string {
	list := m.session.Processes()
	if len(list) == 0 {
		return "no processes running"
	}
	widest := 0
	for _, p := range list {
		widest = max(widest, lipgloss.Width(p.Name))
	}
	rows := []string{app.DescribeProcesses(list) + " · /processes stop <name> ends one"}
	for _, p := range list {
		row := padRight(p.Name, widest+2) + p.Command + " · " + p.Place
		if p.Stopping {
			row += " · stopping"
		}
		rows = append(rows, row)
	}
	return strings.Join(rows, "\n")
}

// processSuggestions completes the name of a process to stop. It suggests nothing until
// the user has begun to write that, so that enter after the command only lists them.
func (m Model) processSuggestions(raw string) ([]suggestion, bool) {
	arg, ok := strings.CutPrefix(raw, "/processes ")
	if !ok {
		return nil, false
	}
	var out []suggestion
	for _, p := range m.session.Processes() {
		full := stopPrefix + p.Name
		if arg == full {
			return nil, true
		}
		if arg != "" && strings.HasPrefix(full, arg) {
			out = append(out, suggestion{label: full, desc: p.Command, insert: "/processes " + full})
		}
	}
	return out, true
}
