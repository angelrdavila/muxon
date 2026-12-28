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

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/eval"
)

const (
	defaultTrials = "1"
	defaultBudget = "5"
)

// Provider is one provider the menu offers.
type Provider struct {
	Name     string
	KeyEnv   string
	KeyFound bool
	Models   []config.ModelDef
}

// Options is the data the menu chooses from. SkipCommands opens the menu on
// the eval questions instead of the list of project tasks.
type Options struct {
	Providers    []Provider
	Tasks        []eval.PreparedTask
	SkipCommands bool
}

// Selection is a confirmed eval run. TaskIDs is empty when every task is
// selected, and a BudgetUSD of zero means no limit.
type Selection struct {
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
	first     step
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
	m := menu{
		opts:   opts,
		picked: make([]bool, len(opts.Tasks)),
		trials: numberInput(defaultTrials),
		budget: numberInput(defaultBudget),
	}
	m.pickAll(true)
	m.trials.Focus()
	if opts.SkipCommands {
		m.first = stepProvider
	}
	m.step = m.first
	return m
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
		if m.step == m.first {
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

// nextArea selects the tasks of the next area that has any, then every task.
func (m *menu) nextArea() {
	areas := eval.Areas()
	for m.area < len(areas) {
		area := areas[m.area]
		m.area++
		found := false
		for i, task := range m.opts.Tasks {
			m.picked[i] = slices.Contains(task.Task.Areas, area)
			found = found || m.picked[i]
		}
		if found {
			m.notice = "Selected the tasks that test " + string(area) + "."
			return
		}
	}
	m.area = 0
	m.pickAll(true)
	m.notice = "Selected every task."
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
	case stepProvider:
		return len(m.opts.Providers)
	case stepModel:
		return len(m.provider().Models)
	case stepTasks:
		return len(m.opts.Tasks)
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
	sel := Selection{Provider: m.provider().Name, Model: m.model().ID, Trials: trials, BudgetUSD: budget}
	if m.pickedCount() < len(m.picked) {
		for i, on := range m.picked {
			if on {
				sel.TaskIDs = append(sel.TaskIDs, m.opts.Tasks[i].Task.ID)
			}
		}
	}
	return sel, nil
}
