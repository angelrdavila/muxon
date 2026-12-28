package tui

import (
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func TestModelCommandSwitchesWorker(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	m := sessionModel(t.TempDir())
	m.modelCommand("qwen3-coder")
	if m.opt.WorkerModel != "qwen3-coder" {
		t.Fatalf("WorkerModel = %q, want qwen3-coder", m.opt.WorkerModel)
	}
	md, err := m.opt.Manifest.ResolveRole("worker")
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
	if m.opt.WorkerModel == "nope" {
		t.Fatal("switched to an unknown model")
	}
	if !strings.Contains(m.transcriptText(), "unknown model nope") {
		t.Fatalf("transcript %q", m.transcriptText())
	}
}

func TestModelSuggestionsFilter(t *testing.T) {
	m := sessionModel(t.TempDir())
	m.modelChoices = []string{"kimi-k2.7-code", "qwen3-coder"}
	m.opt.WorkerModel = "kimi-k2.7-code"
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
	m.opt.WorkerModel = "kimi-k2.7-code"
	updated, _ := m.Update(tea.KeyMsg{Type: tea.KeyDown})
	m = updated.(Model)
	updated, _ = m.Update(tea.KeyMsg{Type: tea.KeyEnter})
	m = updated.(Model)
	if m.modelPicker {
		t.Fatal("picker stayed open")
	}
	if m.opt.WorkerModel != "qwen3-coder" {
		t.Fatalf("WorkerModel = %q, want qwen3-coder", m.opt.WorkerModel)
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

func TestConnectedProviderKeepsParallelAcrossModelSwitch(t *testing.T) {
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	choice := ProviderChoice{
		ID:        "opencode-go",
		Title:     "OpenCode Go",
		BaseURL:   "https://opencode.ai/zen/go/v1",
		APIKeyEnv: "OPENCODE_API_KEY",
		ModelID:   "opencode-go-luna",
		ModelName: "gpt-6-luna",
	}
	installChoice(manifest, choice)
	connected, err := manifest.ResolveModel(choice.ModelID)
	if err != nil {
		t.Fatal(err)
	}
	if !connected.Capabilities.ParallelToolCalls || connected.Capabilities.ToolProtocol != "native" {
		t.Fatalf("connected capabilities = %+v", connected.Capabilities)
	}
	installWorkerModel(manifest, choice.ID, choice.ModelName)
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if worker.ID != choice.ModelID || !worker.Capabilities.ParallelToolCalls {
		t.Fatalf("worker after connect = %+v", worker)
	}
	installWorkerModel(manifest, choice.ID, "gpt-6-luna-next")
	switched, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if switched.Model != "gpt-6-luna-next" || !switched.Capabilities.ParallelToolCalls {
		t.Fatalf("worker after /model = %+v", switched)
	}
}

func TestDefaultModelsAreInManifest(t *testing.T) {
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ProviderChoices() {
		if c.Local {
			continue
		}
		md, err := manifest.ResolveModel(c.ModelID)
		if err != nil {
			t.Fatal(err)
		}
		if md.Provider != c.ID || md.Model != c.ModelName || md.InputPerM == 0 {
			t.Errorf("%s default %q does not match priced manifest entry %+v", c.Title, c.ModelName, md)
		}
	}
}

func TestStartupRestoresSavedModel(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	m := sessionModel(t.TempDir())
	m.modelCommand("zai-org/GLM-5.3-Flash")
	tests := []struct{ provider, start, want string }{
		{provider: "deepinfra", start: "Qwen/Qwen4-35B-A3B", want: "zai-org/GLM-5.3-Flash"},
		{provider: "opencode-go", start: "kimi-k2.7-code", want: "kimi-k2.7-code"},
	}
	for _, tt := range tests {
		got := NewModel(Options{
			Workspace: t.TempDir(), Trusted: true, Provider: scripted.New(nil),
			ProviderID: tt.provider, WorkerModel: tt.start,
		})
		if got.opt.WorkerModel != tt.want {
			t.Errorf("%s WorkerModel = %q, want %q", tt.provider, got.opt.WorkerModel, tt.want)
		}
	}
}
