package tui

import (
	"errors"
	"strings"
	"testing"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testspeech"
)

// withSpeech is a session with a microphone and a speech model for tests. The model is there
// if installed is set.
func withSpeech(t *testing.T, installed bool) (Model, *testspeech.Fake) {
	t.Helper()
	m, _, _ := withClipboard(t)
	fake := testspeech.New()
	m.dictation = app.NewDictation(app.DictationOptions{
		Record: func([]string) (app.Recording, error) { return fake.Record() },
		Model:  func(config.DictationConfig) app.SpeechModel { return fake },
	})
	if installed {
		if err := m.dictation.SetUp(t.Context(), func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	return m, fake
}

func hit(m Model, key tea.KeyMsg) (Model, tea.Cmd) {
	updated, cmd := m.Update(key)
	return updated.(Model), cmd
}

func reply(m Model, cmd tea.Cmd) (Model, tea.Cmd) {
	updated, next := m.Update(cmd())
	return updated.(Model), next
}

var (
	ctrlR    = tea.KeyMsg{Type: tea.KeyCtrlR}
	enterKey = tea.KeyMsg{Type: tea.KeyEnter}
	escKey   = tea.KeyMsg{Type: tea.KeyEsc}
)

func TestDictate(t *testing.T) {
	m, fake := withSpeech(t, true)
	m.input.SetValue("please")
	for _, finish := range []tea.KeyMsg{ctrlR, enterKey} {
		m, _ = hit(m, ctrlR)
		if !fake.Listening() || !strings.Contains(m.View(), "listening…") {
			t.Fatalf("ctrl+r does not listen:\n%s", m.View())
		}
		var write tea.Cmd
		m, write = hit(m, finish)
		if !strings.Contains(m.View(), "writing down what you said…") {
			t.Errorf("%s shows:\n%s", finish, m.View())
		}
		if early, _ := enter(t, m, "too early"); early.events != nil || early.input.Value() != "too early" {
			t.Error("a goal was sent before the text was there")
		}
		m, _ = reply(m, write)
	}
	if got := m.input.Value(); got != "please make it blue make it blue" || m.events != nil || m.dictating != nil {
		t.Errorf("the prompt has %q, a goal runs: %t", got, m.events != nil)
	}
}

func TestDictationThatIsNotWanted(t *testing.T) {
	m, fake := withSpeech(t, true)
	for _, key := range []tea.KeyMsg{escKey, {Type: tea.KeyCtrlC}} {
		var ended tea.Cmd
		m, ended = enter(t, m, "/dictate")
		if !fake.Listening() || ended == nil {
			t.Fatal("/dictate does not listen")
		}
		m, _ = hit(m, key)
		if fake.Listening() || m.dictating != nil || m.input.Value() != "" {
			t.Errorf("%s does not stop listening", key)
		}
	}
	fake.Fail(errors.New("the zorp broke"))
	m, ended := hit(m, ctrlR)
	m, write := reply(m, ended)
	m, _ = reply(m, write)
	if text := m.transcriptText(); !strings.HasSuffix(text, "[error] the zorp broke") || m.dictating != nil {
		t.Errorf("a microphone that fails gives:\n%s", text)
	}
}

func TestDictateWithoutModel(t *testing.T) {
	m, fake := withSpeech(t, false)
	m, offer := hit(m, ctrlR)
	m, _ = reply(m, offer)
	if text := m.transcriptText(); fake.Ready() || !strings.Contains(text, "zorp-hears") || !strings.Contains(text, "/dictate download") {
		t.Errorf("without a model it says:\n%s", text)
	}
	m, setUp := enter(t, m, "/dictate download")
	if !strings.Contains(m.View(), "getting the speech model…") {
		t.Errorf("the download is not shown:\n%s", m.View())
	}
	batch := setUp().(tea.BatchMsg)
	news := make(chan tea.Msg, len(batch))
	for _, cmd := range batch {
		go func() { news <- cmd() }()
	}
	for range batch {
		updated, _ := m.Update(<-news)
		m = updated.(Model)
	}
	if !fake.Ready() {
		t.Error("the model was not downloaded")
	}
	if text := m.transcriptText(); !strings.HasSuffix(text, "dictation is ready · press ctrl+r and speak") {
		t.Errorf("after the download it says:\n%s", text)
	}
	m, _ = enter(t, m, "/dictate zorp")
	if text := m.transcriptText(); !strings.HasSuffix(text, "usage: /dictate, or /dictate download") {
		t.Errorf("says:\n%s", text)
	}
}
