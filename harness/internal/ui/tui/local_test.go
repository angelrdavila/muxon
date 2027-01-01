package tui

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider/ollama"
)

const twoLocalModels = `{"models":[
{"name":"tiny:1b","details":{"context_length":4096},"capabilities":["completion"]},
{"name":"coder:30b","details":{"context_length":262144},"capabilities":["completion","tools"]}]}`

func setupOllama(t *testing.T, tags string) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(tags))
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMA_HOST", srv.URL)
}

func update(m Model, msg tea.Msg) (Model, tea.Cmd) {
	next, cmd := m.Update(msg)
	return next.(Model), cmd
}

// listLocal runs the model listing that connecting to Ollama starts.
func listLocal(t *testing.T, m Model) Model {
	t.Helper()
	if !m.modelPicker {
		t.Fatalf("the model picker is not open: %s", m.transcriptText())
	}
	m.modelsLoading = false
	m, _ = update(m, m.loadModels()())
	return m
}

func contextWindow(t *testing.T, m Model) int {
	t.Helper()
	client, ok := m.conn().Provider.(*ollama.Client)
	if !ok {
		t.Fatalf("provider = %T", m.conn().Provider)
	}
	return client.ContextWindow
}

func TestProvidersConnectsOllamaWithoutKey(t *testing.T) {
	setupOllama(t, twoLocalModels)
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
	m.input.SetValue("/providers")
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyEnter})
	if view := m.View(); !strings.Contains(view, "Ollama") || !strings.Contains(view, "free, no key") {
		t.Fatalf("the picker does not offer Ollama:\n%s", view)
	}
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyUp})
	m, cmd := update(m, tea.KeyMsg{Type: tea.KeyEnter})
	if m.awaitingKey != "" || cmd == nil {
		t.Fatalf("Ollama asked for a key, or did not connect")
	}
	m, _ = update(m, cmd())
	if m.conn().Model != "coder:30b" || contextWindow(t, m) != 32768 {
		t.Fatalf("model = %q, window = %d", m.conn().Model, contextWindow(t, m))
	}
	m = listLocal(t, m)
	if view := m.View(); !strings.Contains(view, "tiny:1b") || !strings.Contains(view, "free") {
		t.Fatalf("the model picker does not list the installed models:\n%s", view)
	}
	m.selectModel("tiny:1b")
	worker, err := m.conn().Manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if worker.Model != "tiny:1b" || worker.Capabilities.ToolProtocol != "two_step" || contextWindow(t, m) != 4096 {
		t.Fatalf("after switching: worker = %+v, window = %d", worker, contextWindow(t, m))
	}

	next := NewModel(Options{Workspace: t.TempDir(), Trusted: true, AutoConnect: config.LastProvider()})
	next, _ = update(next, next.startCmd())
	if next.conn().Model != "tiny:1b" || next.modelPicker {
		t.Fatalf("the next session starts with %q, picker open = %t", next.conn().Model, next.modelPicker)
	}
}

func TestOllamaConnectErrors(t *testing.T) {
	setupOllama(t, `{"models":[]}`)
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true, AutoConnect: "ollama"})
	m, _ = update(m, m.startCmd())
	if m.conn().Provider != nil || !strings.Contains(m.transcriptText(), "ollama pull") {
		t.Errorf("no models: %s", m.transcriptText())
	}
	t.Setenv("OLLAMA_HOST", "127.0.0.1:1")
	m = NewModel(Options{Workspace: t.TempDir(), Trusted: true, AutoConnect: "ollama"})
	m, _ = update(m, m.startCmd())
	if m.conn().Provider != nil || !strings.Contains(m.transcriptText(), "can't reach Ollama") {
		t.Errorf("not running: %s", m.transcriptText())
	}
}
