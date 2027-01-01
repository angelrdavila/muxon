// Package devmenu is the interactive menu of the muxdev project CLI.
package devmenu

import (
	"context"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/charmbracelet/bubbles/textinput"
	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/eval"
)

const (
	defaultTrials = "1"
	defaultBudget = "5"
	checkTrials   = "3"
	checkBudget   = "1"
)

// Provider is one provider the menu offers.
type Provider struct {
	Name     string
	KeyEnv   string
	KeyFound bool
	Models   []config.ModelDef
}

// Options is the data the menu chooses from.
type Options struct {
	Providers []Provider
	// Checks are the small checks, and Tasks the full coding tasks.
	Checks []eval.PreparedTask
	Tasks  []eval.PreparedTask
}

// Selection is a confirmed eval run, of small checks or of full tasks. TaskIDs
// is empty when every one is selected, and a BudgetUSD of zero means no limit.
type Selection struct {
	Checks    bool
	Provider  string
	Model     string
	TaskIDs   []string
	Trials    int
	BudgetUSD float64
}

// Run shows the menu. The second result is false when the user leaves without
// confirming a run.
func Run(ctx context.Context, opts Options) (Selection, bool, error) {
	final, err := tea.NewProgram(newMenu(opts), tea.WithContext(ctx), tea.WithAltScreen()).Run()
	if err != nil {
		return Selection{}, false, fmt.Errorf("menu: %w", err)
	}
	m, ok := final.(menu)
	if !ok || !m.confirmed {
		return Selection{}, false, nil
	}
	sel, err := m.selection()
	return sel, err == nil, err
}

type step int

const (
	stepCommand step = iota
	stepProvider
	stepModel
	stepTasks
	stepLimits
	stepConfirm
	stepCount
)

type menu struct {
	opts      Options
	step      step
	cursors   [stepCount]int
	picked    []bool
	area      int
	trials    textinput.Model
	budget    textinput.Model
	height    int
	notice    string
	confirmed bool
}

func newMenu(opts Options) menu {
	m := menu{opts: opts}
	m.useCommand()
	return m
}

// useCommand resets the later steps for the chosen kind of run.
func (m *menu) useCommand() {
	m.picked = make([]bool, len(m.tasks()))
	m.area = 0
	m.cursors[stepTasks] = 0
	m.trials, m.budget = numberInput(defaultTrials), numberInput(defaultBudget)
	if m.checks() {
		m.trials, m.budget = numberInput(checkTrials), numberInput(checkBudget)
	}
	m.pickAll(true)
	m.trials.Focus()
}

func (m menu) checks() bool { return m.cursors[stepCommand] == 0 }

func (m menu) tasks() []eval.PreparedTask {
	if m.checks() {
		return m.opts.Checks
	}
	return m.opts.Tasks
}

// groups are the names the tab key steps through, and whether a task is in one.
func (m menu) groups() ([]string, func(eval.PreparedTask, string) bool) {
	var names []string
	if m.checks() {
		for _, section := range eval.Sections() {
			names = append(names, string(section))
		}
		return names, func(t eval.PreparedTask, name string) bool {
			return t.Task.Small != nil && string(t.Task.Small.Section) == name
		}
	}
	for _, area := range eval.Areas() {
		names = append(names, string(area))
	}
	return names, func(t eval.PreparedTask, name string) bool {
		return slices.Contains(t.Task.Areas, eval.Area(name))
	}
}

func numberInput(value string) textinput.Model {
	input := textinput.New()
	input.Prompt = ""
	input.CharLimit = 8
	input.Width = 8
	input.SetValue(value)
	return input
}

// Init implements tea.Model.
func (m menu) Init() tea.Cmd { return nil }

// Update implements tea.Model.
func (m menu) Update(msg tea.Msg) (tea.Model, tea.Cmd) {
	switch msg := msg.(type) {
	case tea.WindowSizeMsg:
		m.height = msg.Height
	case tea.KeyMsg:
		return m.handleKey(msg)
	}
	return m, nil
}

func (m menu) handleKey(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	m.notice = ""
	switch msg.String() {
	case "ctrl+c":
		return m, tea.Quit
	case "esc":
		if m.step == stepCommand {
			return m, tea.Quit
		}
		m.step--
		return m, nil
	case "enter":
		return m.advance()
	}
	switch m.step {
	case stepLimits:
		return m.editLimits(msg)
	case stepConfirm:
		return m, nil
	case stepTasks:
		m.toggleTasks(msg.String())
	}
	m.moveCursor(msg.String())
	return m, nil
}

func (m menu) advance() (tea.Model, tea.Cmd) {
	switch m.step {
	case stepCommand:
		m.useCommand()
	case stepProvider:
		if p := m.provider(); !p.KeyFound {
			m.notice = fmt.Sprintf("No key for %s. Set %s in .env, then start muxdev again.", p.Name, p.KeyEnv)
			return m, nil
		}
	case stepTasks:
		if m.pickedCount() == 0 {
			m.notice = "Select at least one task."
			return m, nil
		}
	case stepLimits:
		if _, err := m.selection(); err != nil {
			m.notice = err.Error()
			return m, nil
		}
	case stepConfirm:
		m.confirmed = true
		return m, tea.Quit
	}
	m.step++
	return m, nil
}

func (m *menu) moveCursor(key string) {
	cursor := m.cursors[m.step]
	switch key {
	case "up", "k":
		cursor--
	case "down", "j":
		cursor++
	default:
		return
	}
	m.cursors[m.step] = max(0, min(cursor, m.rowCount()-1))
	if m.step == stepProvider {
		m.cursors[stepModel] = 0
	}
}

func (m *menu) toggleTasks(key string) {
	switch key {
	case " ":
		if cursor := m.cursors[stepTasks]; cursor < len(m.picked) {
			m.picked[cursor] = !m.picked[cursor]
		}
	case "a":
		m.pickAll(m.pickedCount() < len(m.picked))
	case "tab":
		m.nextArea()
	}
}

// nextArea selects the tasks of the next group that has any, then every task.
func (m *menu) nextArea() {
	names, inGroup := m.groups()
	for m.area < len(names) {
		name := names[m.area]
		m.area++
		found := false
		for i, task := range m.tasks() {
			m.picked[i] = inGroup(task, name)
			found = found || m.picked[i]
		}
		if found {
			m.notice = "Selected only " + name + "."
			return
		}
	}
	m.area = 0
	m.pickAll(true)
	m.notice = "Selected everything."
}

func (m menu) editLimits(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "tab", "shift+tab", "up", "down":
		from, to := &m.trials, &m.budget
		if m.budget.Focused() {
			from, to = to, from
		}
		from.Blur()
		cmd := to.Focus()
		return m, cmd
	}
	var cmd tea.Cmd
	if m.trials.Focused() {
		m.trials, cmd = m.trials.Update(msg)
	} else {
		m.budget, cmd = m.budget.Update(msg)
	}
	return m, cmd
}

func (m menu) rowCount() int {
	switch m.step {
	case stepCommand:
		return 2
	case stepProvider:
		return len(m.opts.Providers)
	case stepModel:
		return len(m.provider().Models)
	case stepTasks:
		return len(m.tasks())
	default:
		return 1
	}
}

func (m menu) provider() Provider {
	if cursor := m.cursors[stepProvider]; cursor < len(m.opts.Providers) {
		return m.opts.Providers[cursor]
	}
	return Provider{}
}

func (m menu) model() config.ModelDef {
	models := m.provider().Models
	if cursor := m.cursors[stepModel]; cursor < len(models) {
		return models[cursor]
	}
	return config.ModelDef{}
}

func (m *menu) pickAll(on bool) {
	for i := range m.picked {
		m.picked[i] = on
	}
}

func (m menu) pickedCount() int {
	n := 0
	for _, on := range m.picked {
		if on {
			n++
		}
	}
	return n
}

func (m menu) selection() (Selection, error) {
	trials, err := strconv.Atoi(strings.TrimSpace(m.trials.Value()))
	if err != nil || trials < 1 {
		return Selection{}, fmt.Errorf("trials must be a whole number above zero")
	}
	budget, err := strconv.ParseFloat(strings.TrimSpace(m.budget.Value()), 64)
	if err != nil || math.IsNaN(budget) || math.IsInf(budget, 0) || budget < 0 {
		return Selection{}, fmt.Errorf("budget must be zero or more dollars")
	}
	sel := Selection{Checks: m.checks(), Provider: m.provider().Name, Model: m.model().ID, Trials: trials, BudgetUSD: budget}
	if m.pickedCount() < len(m.picked) {
		for i, on := range m.picked {
			if on {
				sel.TaskIDs = append(sel.TaskIDs, m.tasks()[i].Task.ID)
			}
		}
	}
	return sel, nil
}
