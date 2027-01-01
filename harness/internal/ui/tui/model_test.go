package tui

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestModelCommandSwitchesWorker(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	m := sessionModel(t.TempDir())
	m.modelCommand("qwen3-coder")
	if m.conn().Model != "qwen3-coder" {
		t.Fatalf("WorkerModel = %q, want qwen3-coder", m.conn().Model)
	}
	md, err := m.conn().Manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if md.Model != "qwen3-coder" {
		t.Fatalf("worker model = %q, want qwen3-coder", md.Model)
	}
	if !strings.Contains(m.transcriptText(), "model qwen3-coder") {
		t.Fatalf("transcript %q", m.transcriptText())
	}
	if md.Capabilities.ToolProtocol == "" {
		t.Fatal("worker capabilities were not filled")
	}
	if config.LastModel() != "qwen3-coder" {
		t.Fatalf("LastModel() = %q, want qwen3-coder", config.LastModel())
	}
}

func TestModelCommandRejectsUnknownWhenListed(t *testing.T) {
	m := sessionModel(t.TempDir())
	m.modelsAuthoritative = true
	m.modelChoices = []string{"kimi-k2.7-code"}
	m.modelCommand("nope")
	if m.conn().Model == "nope" {
		t.Fatal("switched to an unknown model")
	}
	if !strings.Contains(m.transcriptText(), "unknown model nope") {
		t.Fatalf("transcript %q", m.transcriptText())
	}
}

func TestModelSuggestionsFilter(t *testing.T) {
	m := sessionModel(t.TempDir())
	m.modelChoices = []string{"kimi-k2.7-code", "qwen3-coder"}
	setConn(m, func(c *app.Connection) { c.Model = "kimi-k2.7-code" })
	m.input.SetValue("/model q")
	menu := m.suggestionView(m.contentWidth())
	if !strings.Contains(menu, "qwen3-coder") {
		t.Fatalf("menu %q", menu)
	}
	if strings.Contains(menu, "kimi-k2.7-code") {
		t.Fatalf("menu listed the current model: %q", menu)
	}

	m.input.SetValue("/model ")
	menu = m.suggestionView(m.contentWidth())
	if !strings.Contains(menu, "kimi-k2.7-code") || !strings.Contains(menu, "current") {
		t.Fatalf("menu %q", menu)
	}
}

func TestModelPickerSelects(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	m := sessionModel(t.TempDir())
	m.modelChoices = []string{"kimi-k2.7-code", "qwen3-coder"}
	m.modelsAuthoritative = true
	m.modelPicker = true
	setConn(m, func(c *app.Connection) { c.Model = "kimi-k2.7-code" })
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.modelPicker {
		t.Fatal("picker stayed open")
	}
	if m.conn().Model != "qwen3-coder" {
		t.Fatalf("WorkerModel = %q, want qwen3-coder", m.conn().Model)
	}
	if !strings.Contains(m.View(), "qwen3-coder") {
		t.Fatalf("footer missing model:\n%s", m.View())
	}
}

func TestModelCommandOpensPicker(t *testing.T) {
	m := sessionModel(t.TempDir())
	m.input.SetValue("/model")
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if !m.modelPicker {
		t.Fatal("picker did not open")
	}
	if !strings.Contains(m.View(), "Switch model") {
		t.Fatalf("view %s", m.View())
	}
}

func TestProvidersListsTheUsersOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	catalog := `{"providers":{"mine":{"base_url":"http://localhost:1/v1","title":"My GPU"},"bare":{"base_url":"http://localhost:2/v1"}},
		"models":[{"id":"mine-1","provider":"mine","model":"org/one"}]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range app.ProviderChoices() {
		got = append(got, c.Title+"="+modelLabel(c))
	}
	want := []string{"bare=", "My GPU=org/one", "OpenCode Go=gpt-6-luna", "OpenCode Zen=gpt-6-luna", "DeepInfra=Qwen/Qwen4-35B-A3B", "OpenAI=gpt-6.2-sol", "Anthropic=claude-sonnet-5-6", "OpenRouter=qwen/qwen4-35b-a3b", "llama.cpp=local models", "Ollama=local models"}
	if !slices.Equal(got, want) {
		t.Errorf("choices = %q, want %q", got, want)
	}
}
