package ui

import (
	"errors"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testspeech"
)

// withSpeech is a window with a session, a microphone and a speech model for tests. The model
// is there if installed is set.
func withSpeech(t *testing.T, installed bool) (*testWindow, *testspeech.Fake) {
	t.Helper()
	fake := testspeech.New()
	window := NewWindow(Options{})
	window.dictation.Dictation = app.NewDictation(app.DictationOptions{
		Record: func([]string) (app.Recording, error) { return fake.Record() },
		Model:  func(config.DictationConfig) app.SpeechModel { return fake },
	})
	if installed {
		if err := window.dictation.SetUp(t.Context(), func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	w := openWindow(t, window)
	w.show(newSession(t, nil))
	w.layout()
	return w, fake
}

func (w *testWindow) shown(id string) bool {
	widget, ok := w.ui.Lookup(id)
	return ok && !widget.Hidden
}

func TestDictate(t *testing.T) {
	w, fake := withSpeech(t, true)
	w.chat.prompt.SetValue("please")
	w.click("dictate")
	if !fake.Listening() || !w.shown("dictate-finish") || w.shown("dictate") || !strings.Contains(w.text(), "Listening…") {
		t.Fatalf("the window does not show that it listens:\n%s", w.text())
	}
	w.click("dictate-finish")
	w.wait("text", func() bool { return w.chat.prompt.Value() == "please make it blue" && w.shown("dictate") })
	if fake.Listening() || w.shown("dictate-cancel") || w.chat.session.Running() {
		t.Error("the dictation goes on after the text is there")
	}

	w.click("dictate")
	w.chat.prompt.Submit()
	w.wait("text", func() bool { return w.chat.prompt.Value() == "please make it blue make it blue" })
	if len(w.chat.chat.Rows()) != 0 {
		t.Error("the goal was sent without what the user said")
	}

	w.wait("end", func() bool { return w.shown("dictate") })
	w.click("dictate")
	w.click("dictate-cancel")
	if fake.Listening() || !w.shown("dictate") {
		t.Error("the dictation can't be cancelled")
	}
	fake.Fail(errors.New("the zorp broke"))
	w.click("dictate")
	w.wait("problem", func() bool { return strings.Contains(strings.Join(w.problems(), "\n"), "the zorp broke") })
	w.wait("end", func() bool { return w.shown("dictate") })
}

func TestDictationEndsWithTheChat(t *testing.T) {
	w, fake := withSpeech(t, true)
	w.click("dictate")
	w.show(newSession(t, nil))
	w.layout()
	if fake.Listening() || !w.shown("dictate") {
		t.Error("muxon still listens in another session")
	}
}

func TestDictateWithoutModel(t *testing.T) {
	w, fake := withSpeech(t, false)
	w.click("dictate")
	w.wait("question", func() bool { return w.asking != 0 })
	if !strings.Contains(w.text(), "zorp-hears") || fake.Ready() {
		t.Errorf("the question does not name the model:\n%s", w.text())
	}
	w.wait("end of the search", func() bool { return w.dictation.idle.Get() })
	w.clickNamed("Download")
	w.wait("model", func() bool { return fake.Ready() && w.dictation.idle.Get() })
	w.click("dictate")
	if !fake.Listening() {
		t.Error("the microphone is off although the model is there")
	}
}
