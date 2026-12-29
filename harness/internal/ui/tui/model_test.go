package tui

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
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
	luna, err := manifest.ResolveModel("opencode-go-luna")
	if err != nil {
		t.Fatal(err)
	}
	choice := ProviderChoice{ID: "opencode-go", Title: "OpenCode Go", Def: manifest.Providers["opencode-go"], Model: *luna}
	installChoice(manifest, choice)
	connected, err := manifest.ResolveModel(choice.Model.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !connected.Capabilities.ParallelToolCalls || connected.Capabilities.ToolProtocol != "native" {
		t.Fatalf("connected capabilities = %+v", connected.Capabilities)
	}
	installWorkerModel(manifest, choice.ID, choice.Model.Model)
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if worker.ID != choice.Model.ID || !worker.Capabilities.ParallelToolCalls {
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
	t.Setenv("MUXON_HOME", t.TempDir())
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ProviderChoices() {
		if c.Local {
			continue
		}
		md, err := manifest.ResolveModel(c.Model.ID)
		if err != nil {
			t.Fatal(err)
		}
		if md.Provider != c.ID || md.Model != c.Model.Model || md.InputPerM == 0 {
			t.Errorf("%s default %q does not match priced manifest entry %+v", c.Title, c.Model.Model, md)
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

func TestProvidersListsTheUsersOwn(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	catalog := `{"providers":{"mine":{"base_url":"http://localhost:1/v1","title":"My GPU"},"bare":{"base_url":"http://localhost:2/v1"}},
		"models":[{"id":"mine-1","provider":"mine","model":"org/one"}]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, c := range ProviderChoices() {
		got = append(got, c.Title+"="+c.modelLabel())
	}
	want := []string{"bare=", "My GPU=org/one", "OpenCode Go=kimi-k2.7-code", "DeepInfra=Qwen/Qwen4-35B-A3B", "OpenAI=gpt-5", "Anthropic=claude-sonnet-5-6", "Ollama=local models"}
	if !slices.Equal(got, want) {
		t.Errorf("choices = %q, want %q", got, want)
	}
}

func TestConnectAsksAnUnknownProviderForItsModels(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"data":[{"id":"org/one"},{"id":"org/two"}]}`))
	}))
	defer srv.Close()
	if err := config.RememberProvider("bare", srv.URL, ""); err != nil {
		t.Fatal(err)
	}
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
	choice, ok := choiceByArg("bare")
	if !ok {
		t.Fatal("the provider from catalog.json is not offered")
	}
	msg, ok := m.beginConnect(choice, "key")().(providerConnected)
	if !ok || msg.err != nil || !msg.chooseModel {
		t.Fatalf("connect = %+v", msg)
	}
	m.finishConnect(msg)
	if m.opt.WorkerModel != "org/one" || m.opt.ProviderID != "bare" {
		t.Errorf("worker = %q of %q, want org/one of bare", m.opt.WorkerModel, m.opt.ProviderID)
	}
}

func TestConnectChecksTheKeyOfAnyProvider(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"type":"error","error":{"type":"authentication_error","message":"invalid x-api-key"}}`))
	}))
	defer srv.Close()
	if err := config.RememberProvider("anthropic", srv.URL, ""); err != nil {
		t.Fatal(err)
	}
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
	choice, _ := choiceByArg("anthropic")
	msg, ok := m.beginConnect(choice, "bad")().(providerConnected)
	if !ok || msg.err == nil {
		t.Fatalf("connect with a bad key = %+v, want an error", msg)
	}
}
