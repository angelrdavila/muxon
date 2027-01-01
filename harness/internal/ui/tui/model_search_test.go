package tui

import (
	"fmt"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"
	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

func press(t *testing.T, m Model, msgs ...tea.KeyMsg) Model {
	t.Helper()
	for _, msg := range msgs {
		updated, _ := m.Update(msg)
		m = updated.(Model)
	}
	return m
}

func typed(text string) tea.KeyMsg {
	return tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune(text)}
}

func pickerModel(t *testing.T, width, height int, models []provider.ModelInfo) Model {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	m := sessionModel(t.TempDir())
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	setConn(m, func(c *app.Connection) { c.Manifest, c.ProviderID, c.Model = manifest, "opencode-go", "kimi-k2.7-code" })
	updated, _ := m.Update(tea.WindowSizeMsg{Width: width, Height: height})
	m = updated.(Model)
	m.modelCommand("")
	updated, _ = m.Update(modelsLoaded{list: app.ModelList{Models: models}})
	return updated.(Model)
}

func chatModels(ids ...string) []provider.ModelInfo {
	out := make([]provider.ModelInfo, len(ids))
	for i, id := range ids {
		out[i] = provider.ModelInfo{ID: id, Kind: "chat"}
	}
	return out
}

func longList() []provider.ModelInfo {
	models := chatModels("gpt-6-luna", "kimi-k2.7-code")
	for i := range 240 {
		models = append(models, provider.ModelInfo{ID: fmt.Sprintf("vendor/model-%03d-instruct", i), Kind: "chat"})
	}
	return append(models, provider.ModelInfo{ID: "text-embedding-3-small", Kind: "embedding"})
}

func TestFilterModels(t *testing.T) {
	m := pickerModel(t, 80, 24, chatModels("kimi-k2.7-code", "Qwen/Qwen3-Coder", "Qwen/Qwen3-32B", "gpt-6-luna-next", "gpt-6-luna", "go-mini"))
	tests := []struct {
		query string
		want  string
	}{
		{query: "  ", want: "kimi-k2.7-code,gpt-6-luna,Qwen/Qwen3-Coder,Qwen/Qwen3-32B,gpt-6-luna-next,go-mini"},
		{query: "QWEN", want: "Qwen/Qwen3-Coder,Qwen/Qwen3-32B"},
		{query: "coder qwen", want: "Qwen/Qwen3-Coder"},
		{query: "opencode 32b", want: "Qwen/Qwen3-32B"},
		{query: "gpt-6-luna", want: "gpt-6-luna,gpt-6-luna-next"},
		{query: "go", want: "go-mini,kimi-k2.7-code,gpt-6-luna,Qwen/Qwen3-Coder,Qwen/Qwen3-32B,gpt-6-luna-next"},
		{query: "qwen luna", want: ""},
	}
	for _, tt := range tests {
		t.Run(tt.query, func(t *testing.T) {
			if got := strings.Join(m.filterModels(tt.query), ","); got != tt.want {
				t.Errorf("filterModels(%q) = %s, want %s", tt.query, got, tt.want)
			}
		})
	}
}

func TestModelPickerKeysEditQuery(t *testing.T) {
	m := pickerModel(t, 80, 24, chatModels("kimi-k2.7-code", "jkq-one", "jkq-two"))
	m = press(t, m, typed("j"), typed("k"), typed("q"), tea.KeyMsg{Type: tea.KeySpace, Runes: []rune(" ")}, typed("twx"))
	if got := m.modelSearch.Value(); got != "jkq twx" {
		t.Fatalf("query = %q, want %q", got, "jkq twx")
	}
	if view := m.View(); !strings.Contains(view, `No models match "jkq twx"`) || !strings.Contains(view, "0 of 3") {
		t.Fatalf("no-match view:\n%s", view)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEnter}, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyUp})
	if !m.modelPicker || m.conn().Model != "kimi-k2.7-code" {
		t.Fatal("enter with no match changed the model or closed the picker")
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyBackspace})
	if view := m.View(); !strings.Contains(view, "1 of 3") || !strings.Contains(view, "jkq-two") {
		t.Fatalf("view after backspace:\n%s", view)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if !m.modelPicker || m.modelSearch.Value() != "" {
		t.Fatalf("first esc: open = %v, query = %q", m.modelPicker, m.modelSearch.Value())
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.modelPicker {
		t.Fatal("second esc left the picker open")
	}
}

func TestModelPickerSelectsFilteredModel(t *testing.T) {
	m := pickerModel(t, 80, 24, chatModels("kimi-k2.7-code", "alpha", "qwen-a", "qwen-b"))
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyDown}, typed("qwen"))
	if m.modelPickerIndex != 0 {
		t.Fatalf("index after typing = %d, want 0", m.modelPickerIndex)
	}
	m = press(t, m, tea.KeyMsg{Type: tea.KeyDown}, tea.KeyMsg{Type: tea.KeyEnter})
	if m.modelPicker || m.conn().Model != "qwen-b" {
		t.Fatalf("open = %v, WorkerModel = %q, want qwen-b", m.modelPicker, m.conn().Model)
	}
	m.modelCommand("")
	if m.modelSearch.Value() != "" || m.modelChoices[m.modelPickerIndex] != "qwen-b" {
		t.Fatalf("reopened with query %q on %q", m.modelSearch.Value(), m.modelChoices[m.modelPickerIndex])
	}
}

func TestModelPickerKeepsQueryWhenListArrives(t *testing.T) {
	m := pickerModel(t, 80, 24, nil)
	m = press(t, m, typed("luna"))
	updated, _ := m.Update(modelsLoaded{list: app.ModelList{Models: longList()}})
	m = press(t, updated.(Model), tea.KeyMsg{Type: tea.KeyEnter})
	if m.conn().Model != "gpt-6-luna" {
		t.Fatalf("WorkerModel = %q, want gpt-6-luna", m.conn().Model)
	}
}

func TestModelPickerFitsTerminal(t *testing.T) {
	for _, size := range [][2]int{{80, 12}, {80, 18}, {80, 19}, {80, 24}, {40, 14}, {140, 50}} {
		t.Run(fmt.Sprintf("%dx%d", size[0], size[1]), func(t *testing.T) {
			m := pickerModel(t, size[0], size[1], longList())
			for _, step := range []int{0, 1, 7, 120, 240, 241} {
				for m.modelPickerIndex != step {
					m = press(t, m, tea.KeyMsg{Type: tea.KeyDown})
				}
				view := m.View()
				if got := lipgloss.Height(view); got > size[1] {
					t.Fatalf("step %d: view is %d lines, want at most %d:\n%s", step, got, size[1], view)
				}
				picker := m.modelPickerView()
				if got := lipgloss.Width(picker); got > m.contentWidth() {
					t.Fatalf("step %d: picker is %d wide, want at most %d", step, got, m.contentWidth())
				}
				name := truncateRight(m.modelChoices[m.modelPickerIndex], m.modelPickerWidth()-2)
				if !strings.Contains(picker, "❯ "+name) || !strings.Contains(picker, "242 of 242") {
					t.Fatalf("step %d: picker missing selection %q or count:\n%s", step, name, picker)
				}
			}
			before := lipgloss.Height(m.modelPickerView())
			m = press(t, m, typed("model-239"))
			if view := m.View(); lipgloss.Height(view) > size[1] || !strings.Contains(view, "1 of 242") {
				t.Fatalf("filtered view:\n%s", view)
			}
			if after := lipgloss.Height(m.modelPickerView()); after != before {
				t.Errorf("picker height changed from %d to %d while filtering", before, after)
			}
		})
	}
}

func TestModelPickerShowsUsableModelsFirst(t *testing.T) {
	models := append(chatModels("aaa-chat", "gpt-6-luna", "kimi-k2.7-code"),
		provider.ModelInfo{ID: "bbb-untyped"},
		provider.ModelInfo{ID: "text-embedding-3-small", Kind: "embedding"})
	m := pickerModel(t, 100, 24, models)
	want := []string{"kimi-k2.7-code", "gpt-6-luna", "aaa-chat", "bbb-untyped"}
	if !slices.Equal(m.modelChoices, want) {
		t.Fatalf("modelChoices = %v, want %v", m.modelChoices, want)
	}
	view := m.View()
	for _, text := range []string{"OpenCode Go", "4 of 4", "1 non-chat hidden", "1 of unknown type", "$0.10 in / $0.50 out per 1M"} {
		if !strings.Contains(view, text) {
			t.Errorf("view missing %q:\n%s", text, view)
		}
	}
	m.modelCommand("text-embedding-3-small")
	if m.conn().Model != "kimi-k2.7-code" || !strings.Contains(m.transcriptText(), "not a chat model (embedding)") {
		t.Fatalf("WorkerModel = %q, transcript %q", m.conn().Model, m.transcriptText())
	}
}

func TestModelSuggestionsUseSearch(t *testing.T) {
	m := pickerModel(t, 80, 24, chatModels("kimi-k2.7-code", "Qwen/Qwen3-Coder", "Qwen/Qwen3-32B"))
	m.modelPicker = false
	m.input.SetValue("/model CODER qwen")
	if got := labels(m.currentSuggestions()); !slices.Equal(got, []string{"Qwen/Qwen3-Coder"}) {
		t.Fatalf("suggestions = %v", got)
	}
	picked := press(t, m, tea.KeyMsg{Type: tea.KeyEnter})
	if picked.conn().Model != "Qwen/Qwen3-Coder" {
		t.Fatalf("WorkerModel = %q, want Qwen/Qwen3-Coder", picked.conn().Model)
	}
	m.input.SetValue("/model zzz")
	if view := m.View(); !strings.Contains(view, "no matching models") {
		t.Fatalf("view:\n%s", view)
	}
}
