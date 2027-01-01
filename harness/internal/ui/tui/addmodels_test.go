package tui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func setupFiles(t *testing.T) (*testutil.ModelHub, Model) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	testutil.LlamaServer(t, testutil.LlamaWorks)
	t.Cleanup(app.StopServers)
	one := testutil.ModelFile(1, nil)
	hub := testutil.NewModelHub(t, map[string][]byte{"ada/zorp/zorp-Q1.gguf": one, "ada/zorp/zorp-Q2.gguf": append(testutil.ModelFile(1, nil), make([]byte, 5000)...)})
	m := NewModel(Options{Workspace: t.TempDir(), Trusted: true})
	m, _ = update(m, tea.WindowSizeMsg{Width: 120, Height: 40})
	return hub, m
}

// submit types a line and presses enter.
func submit(m Model, line string) (Model, tea.Cmd) {
	if m.addingTo != nil {
		m.sourceInput.SetValue(line)
	} else {
		m.input.SetValue(line)
	}
	return update(m, tea.KeyMsg{Type: tea.KeyEnter})
}

// loop runs commands in the background, as the program does.
type loop struct {
	t        *testing.T
	messages chan tea.Msg
}

func newLoop(t *testing.T) loop { return loop{t: t, messages: make(chan tea.Msg, 100)} }

func (l loop) run(cmd tea.Cmd) {
	if cmd == nil {
		return
	}
	go func() {
		msg := cmd()
		if batch, ok := msg.(tea.BatchMsg); ok {
			for _, cmd := range batch {
				l.run(cmd)
			}
			return
		}
		l.messages <- msg
	}()
}

// finish runs cmd and what follows from it until done is true.
func (l loop) finish(m Model, cmd tea.Cmd, done func(Model) bool) Model {
	l.t.Helper()
	l.run(cmd)
	limit := time.After(30 * time.Second)
	for !done(m) {
		select {
		case msg := <-l.messages:
			m, cmd = update(m, msg)
			l.run(cmd)
		case <-limit:
			l.t.Fatalf("it takes too long; the chat has:\n%s", m.transcriptText())
		}
	}
	return m
}

func connectedTo(model string) func(Model) bool {
	return func(m Model) bool { return m.connecting == "" && m.conn().Provider != nil && m.conn().Model == model }
}

func TestAddAModelFromALink(t *testing.T) {
	_, m := setupFiles(t)
	l := newLoop(t)
	m, cmd := submit(m, "/providers llamacpp")
	m = l.finish(m, cmd, func(m Model) bool { return m.addingTo != nil })
	if view := m.View(); !strings.Contains(view, "Add a model to llama.cpp") || !strings.Contains(view, "a link to a GGUF model") {
		t.Fatalf("without models the prompt is not there:\n%s", view)
	}
	m, cmd = submit(m, "ada/zorp")
	m = l.finish(m, cmd, func(m Model) bool { return m.choosing != nil })
	if view := m.View(); !strings.Contains(view, "Choose a model") || !strings.Contains(view, "› zorp-Q1 · ") || !strings.Contains(view, "zorp-Q2 · ") {
		t.Fatalf("the choices are not there:\n%s", view)
	}
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyDown})
	m, cmd = update(m, tea.KeyMsg{Type: tea.KeyEnter})
	m = l.finish(m, cmd, connectedTo("zorp-Q2"))
	if text := m.transcriptText(); !strings.Contains(text, "Added zorp-Q2.") || m.adding != nil {
		t.Errorf("after adding:\n%s", text)
	}
}

func TestAddModelsWithTheCommand(t *testing.T) {
	hub, m := setupFiles(t)
	l := newLoop(t)
	folder := filepath.Join(t.TempDir(), "my models")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(folder, "mine.gguf"), testutil.ModelFile(1, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	m, cmd := submit(m, "/providers llamacpp "+folder)
	m = l.finish(m, cmd, connectedTo("mine"))

	release := hub.Hold()
	defer release()
	m, cmd = submit(m, "/providers llamacpp ada/zorp:q2")
	m = l.finish(m, cmd, func(m Model) bool { return m.adding != nil && strings.Contains(m.adding.note, "Downloading zorp-Q2") })
	if view := m.View(); !strings.Contains(view, "/abort stop") {
		t.Errorf("the download is not shown:\n%s", view)
	}
	m, _ = submit(m, "/providers llamacpp ada/zorp:q1")
	if text := m.transcriptText(); !strings.Contains(text, "still adding a model") {
		t.Errorf("a second download at the same time:\n%s", text)
	}
	m, _ = submit(m, "/abort")
	m = l.finish(m, nil, func(m Model) bool { return m.adding == nil })
	if text := m.transcriptText(); !strings.Contains(text, "stopped adding a model") || m.conn().Model != "mine" {
		t.Errorf("after stopping, the model is %q:\n%s", m.conn().Model, text)
	}

	m, cmd = submit(m, "/providers llamacpp "+filepath.Join(folder, "none.gguf"))
	m = l.finish(m, cmd, func(m Model) bool { return m.adding == nil })
	if text := m.transcriptText(); !strings.Contains(text, "[error] could not add a model: there is no file or folder") {
		t.Errorf("a file that is not there:\n%s", text)
	}
}

func TestAddAModelInThePicker(t *testing.T) {
	_, m := setupFiles(t)
	m, _ = submit(m, "/providers")
	for app.ProviderChoices()[m.pickerIndex].ID != "llamacpp" {
		m, _ = update(m, tea.KeyMsg{Type: tea.KeyDown})
	}
	if view := m.View(); !strings.Contains(view, "a add a model") {
		t.Errorf("the picker does not offer to add a model:\n%s", view)
	}
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyRunes, Runes: []rune("a")})
	if m.addingTo == nil || m.pickerOpen {
		t.Fatal("the prompt is not open")
	}
	m, _ = update(m, tea.KeyMsg{Type: tea.KeyEsc})
	if m.addingTo != nil || !m.input.Focused() {
		t.Error("esc does not close the prompt")
	}
}
