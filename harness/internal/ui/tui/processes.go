package tui

import (
	"fmt"
	"slices"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/process"
)

// shownOutput is how many lines of a process /processes shows.
const shownOutput = 20

// processesChanged says that a process started or ended. ended are those that did so by
// themselves.
type processesChanged struct{ ended []process.Info }

type processStopped struct{ name string }

// processWatch tells the screen when a process starts or ends, also between goals.
type processWatch struct {
	session *app.Session
	changes chan struct{}
	// live are those that ran at the last look, which next takes.
	live []*process.Process
}

func watchProcesses(s *app.Session) *processWatch {
	w := &processWatch{session: s, changes: make(chan struct{}, 1)}
	s.WatchProcesses(func() {
		select {
		case w.changes <- struct{}{}:
		default:
		}
	})
	return w
}

// next waits until a process starts or ends. Only one call may wait at a time.
func (w *processWatch) next() tea.Msg {
	for range w.changes {
		before := w.live
		w.live = w.session.LiveProcesses()
		if slices.Equal(before, w.live) {
			continue
		}
		var ended []process.Info
		for _, p := range before {
			if info := p.Info(); info.State == process.Exited {
				ended = append(ended, info)
			}
		}
		return processesChanged{ended: ended}
	}
	return nil
}

// processesCommand lists the processes, shows the output of one or stops one.
func (m *Model) processesCommand(arg string) tea.Cmd {
	all := m.session.Processes()
	arg = strings.TrimSpace(arg)
	if len(all) == 0 {
		m.appendLine("nothing runs in the background")
		return nil
	}
	if arg == "" {
		m.appendLine(processList(all))
		return nil
	}
	if p := namedProcess(all, arg); p != nil {
		info := p.Info()
		m.appendLine(processLine(info) + "\n" + app.ProcessOutput(p, shownOutput))
		return nil
	}
	name, stop := strings.CutPrefix(arg, "stop")
	if name = strings.TrimSpace(name); !stop {
		m.appendLine(fmt.Sprintf("no process named %q\n%s", arg, processList(all)))
		return nil
	}
	live := m.session.LiveProcesses()
	target := namedProcess(live, name)
	if name == "" && len(live) == 1 {
		target = live[0]
	}
	if target == nil {
		m.appendLine("usage: /processes stop <name>\n" + processList(all))
		return nil
	}
	return func() tea.Msg {
		target.StopByUser()
		return processStopped{name: target.Info().Name}
	}
}

func namedProcess(all []*process.Process, name string) *process.Process {
	for _, p := range all {
		if p.Info().Name == name {
			return p
		}
	}
	return nil
}

func processList(all []*process.Process) string {
	lines := make([]string, len(all))
	for i, p := range all {
		lines[i] = processLine(p.Info())
	}
	return strings.Join(lines, "\n")
}

func processLine(info process.Info) string {
	return info.Name + " · " + app.DescribeProcess(info) + " · " + app.ProcessCommand(info)
}

// processSuggestions completes the names of the processes after /processes.
func (m Model) processSuggestions(raw string) ([]suggestion, bool) {
	slash, ok := ParseSlash(raw)
	if !ok || slash.Name != "processes" || !strings.Contains(raw, " ") {
		return nil, false
	}
	var list []suggestion
	add := func(arg, desc string) {
		if strings.HasPrefix(arg, strings.TrimLeft(slash.Rest, " ")) {
			list = append(list, suggestion{label: arg, desc: desc, insert: "/processes " + arg})
		}
	}
	for _, p := range m.session.Processes() {
		info := p.Info()
		add(info.Name, "show the output · "+app.DescribeProcess(info))
		if info.Live() {
			add("stop "+info.Name, app.ProcessCommand(info))
		}
	}
	return list, true
}
