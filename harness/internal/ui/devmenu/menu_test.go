package devmenu

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/eval"
)

var keys = map[string]tea.KeyMsg{
	"enter":     {Type: tea.KeyEnter},
	"esc":       {Type: tea.KeyEsc},
	"up":        {Type: tea.KeyUp},
	"down":      {Type: tea.KeyDown},
	"tab":       {Type: tea.KeyTab},
	"backspace": {Type: tea.KeyBackspace},
	"ctrl+c":    {Type: tea.KeyCtrlC},
	"space":     {Type: tea.KeySpace, Runes: []rune{' '}},
}

func testOptions() Options {
	return Options{
		Providers: []Provider{
			{Name: "anthropic", KeyEnv: "ANTHROPIC_API_KEY", KeyFound: true, Models: []config.ModelDef{{ID: "big"}, {ID: "small"}}},
			{Name: "deepinfra", KeyEnv: "DEEPINFRA_API_KEY", Models: []config.ModelDef{{ID: "qwen"}}},
			{Name: "opencode", KeyEnv: "OPENCODE_API_KEY", KeyFound: true, Models: []config.ModelDef{{ID: "kimi"}}},
		},
		Checks: []eval.PreparedTask{
			{Task: eval.Task{ID: "edit/a", Prompt: "Edit", Small: &eval.SmallCheck{Section: eval.SectionEdit}}},
			{Task: eval.Task{ID: "tools/b", Prompt: "Call", Small: &eval.SmallCheck{Section: eval.SectionTools}}},
		},
		Tasks: []eval.PreparedTask{
			{Task: eval.Task{ID: "one", Prompt: "Fix one", Areas: []eval.Area{eval.AreaEdit}}},
			{Task: eval.Task{ID: "two", Prompt: "Fix two", Areas: []eval.Area{eval.AreaEdit, eval.AreaPlanning}}},
			{Task: eval.Task{ID: "three", Prompt: "Fix three"}},
		},
	}
}

func press(t *testing.T, m menu, names ...string) (menu, bool) {
	t.Helper()
	quit := false
	for _, name := range names {
		key, ok := keys[name]
		if !ok {
			key = tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(name)}
		}
		next, cmd := m.Update(key)
		m = next.(menu)
		quit = false
		if cmd != nil && (m.confirmed || name == "esc" || name == "ctrl+c") {
			_, quit = cmd().(tea.QuitMsg)
		}
	}
	return m, quit
}

func TestMenuSelections(t *testing.T) {
	tests := []struct {
		name  string
		press []string
		want  Selection
	}{
		{
			name:  "defaults",
			press: []string{"enter", "enter", "enter", "enter", "enter", "enter"},
			want:  Selection{Checks: true, Provider: "anthropic", Model: "big", Trials: 3, BudgetUSD: 1},
		},
		{
			name:  "checks of one section",
			press: []string{"enter", "enter", "enter", "tab", "tab", "enter", "enter", "enter"},
			want:  Selection{Checks: true, Provider: "anthropic", Model: "big", TaskIDs: []string{"tools/b"}, Trials: 3, BudgetUSD: 1},
		},
		{
			name:  "changed from checks to tasks",
			press: []string{"enter", "enter", "enter", "esc", "esc", "esc", "down", "enter", "enter", "enter", "enter", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "big", Trials: 1, BudgetUSD: 5},
		},
		{
			name:  "another model",
			press: []string{"down", "enter", "enter", "down", "enter", "enter", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "small", Trials: 1, BudgetUSD: 5},
		},
		{
			name:  "some tasks and new limits",
			press: []string{"down", "enter", "enter", "enter", "down", "space", "enter", "backspace", "3", "tab", "backspace", "0", ".", "5", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "big", TaskIDs: []string{"one", "three"}, Trials: 3, BudgetUSD: 0.5},
		},
		{
			name:  "one task after clearing all",
			press: []string{"down", "enter", "enter", "enter", "a", "space", "enter", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "big", TaskIDs: []string{"one"}, Trials: 1, BudgetUSD: 5},
		},
		{
			name:  "tasks of one area",
			press: []string{"down", "enter", "enter", "enter", "tab", "enter", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "big", TaskIDs: []string{"one", "two"}, Trials: 1, BudgetUSD: 5},
		},
		{
			name:  "areas without tasks are skipped",
			press: []string{"down", "enter", "enter", "enter", "tab", "tab", "enter", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "big", TaskIDs: []string{"two"}, Trials: 1, BudgetUSD: 5},
		},
		{
			name:  "every task after the last area",
			press: []string{"down", "enter", "enter", "enter", "tab", "tab", "tab", "enter", "enter", "enter"},
			want:  Selection{Provider: "anthropic", Model: "big", Trials: 1, BudgetUSD: 5},
		},
		{
			name:  "back to another provider resets the model",
			press: []string{"down", "enter", "enter", "down", "enter", "esc", "esc", "down", "down", "down", "enter", "enter", "enter", "enter", "enter"},
			want:  Selection{Provider: "opencode", Model: "kimi", Trials: 1, BudgetUSD: 5},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, quit := press(t, newMenu(testOptions()), tt.press...)
			if !m.confirmed || !quit {
				t.Fatalf("confirmed = %t, quit = %t\n%s", m.confirmed, quit, m.View())
			}
			got, err := m.selection()
			if err != nil {
				t.Fatal(err)
			}
			if diff := cmp.Diff(tt.want, got); diff != "" {
				t.Fatalf("selection (-want +got):\n%s", diff)
			}
		})
	}
}

func TestMenuBlocksIncompleteSteps(t *testing.T) {
	tests := []struct {
		name  string
		press []string
		step  step
		want  string
	}{
		{name: "provider without key", press: []string{"down", "enter"}, step: stepProvider, want: "Set DEEPINFRA_API_KEY"},
		{name: "no tasks", press: []string{"enter", "enter", "a", "enter"}, step: stepTasks, want: "at least one task"},
		{name: "zero trials", press: []string{"enter", "enter", "enter", "backspace", "0", "enter"}, step: stepLimits, want: "trials must be"},
		{name: "bad budget", press: []string{"enter", "enter", "enter", "tab", "backspace", "NaN", "enter"}, step: stepLimits, want: "budget must be"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m, _ := press(t, newMenu(testOptions()), append([]string{"down", "enter"}, tt.press...)...)
			if m.step != tt.step {
				t.Errorf("step = %d, want %d", m.step, tt.step)
			}
			if !strings.Contains(m.View(), tt.want) {
				t.Errorf("view is missing %q:\n%s", tt.want, m.View())
			}
		})
	}
}

func TestMenuLeavesWithoutConfirming(t *testing.T) {
	for _, names := range [][]string{{"esc"}, {"ctrl+c"}, {"enter", "enter", "ctrl+c"}, {"enter", "esc", "esc"}} {
		m, quit := press(t, newMenu(testOptions()), names...)
		if !quit || m.confirmed {
			t.Errorf("press %v: quit = %t, confirmed = %t", names, quit, m.confirmed)
		}
	}
}

func TestMenuConfirmShowsCostAndWarning(t *testing.T) {
	m, _ := press(t, newMenu(testOptions()), "down", "enter", "enter", "enter", "enter", "backspace", "2", "enter")
	for _, want := range []string{"anthropic", "big", "6 (3 tasks × 2)", "$5.00", "without a sandbox"} {
		if !strings.Contains(m.View(), want) {
			t.Errorf("view is missing %q:\n%s", want, m.View())
		}
	}
}

func TestVisibleRangeKeepsCursorInView(t *testing.T) {
	for _, height := range []int{0, 5, 12, 40} {
		for cursor := range 15 {
			start, end := visibleRange(cursor, 15, height)
			if start < 0 || end > 15 || cursor < start || cursor >= end {
				t.Errorf("visibleRange(%d, 15, %d) = %d, %d", cursor, height, start, end)
			}
		}
	}
}
