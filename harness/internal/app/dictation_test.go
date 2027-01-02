package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testspeech"
)

// withSpeech is a Dictation with a microphone and a speech model for tests. The model is there
// if installed is set.
func withSpeech(t *testing.T, installed bool) (*Dictation, *testspeech.Fake) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	fake := testspeech.New()
	d := NewDictation(DictationOptions{
		Record: func([]string) (Recording, error) { return fake.Record() },
		Model:  func(config.DictationConfig) SpeechModel { return fake },
	})
	if installed {
		if err := d.SetUp(t.Context(), func(string) {}); err != nil {
			t.Fatal(err)
		}
	}
	return d, fake
}

func begin(t *testing.T, d *Dictation) (ended <-chan struct{}) {
	t.Helper()
	ended, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	return ended
}

func TestDictationSetUp(t *testing.T) {
	d, _ := withSpeech(t, false)
	if _, err := d.Begin(); !errors.Is(err, ErrNoSpeechModel) {
		t.Errorf("Begin() without a model = %v", err)
	}
	if offer, err := d.Offer(t.Context()); err != nil || !strings.Contains(offer, "zorp-hears ("+Size(2_000_000)+")") {
		t.Errorf("Offer() = %q, %v", offer, err)
	}
	var notes []string
	if err := d.SetUp(t.Context(), func(text string) { notes = append(notes, text) }); err != nil || len(notes) == 0 {
		t.Errorf("SetUp() = %v and says %q", err, notes)
	}
	begin(t, d)
}

func TestDictationUsesTheSettings(t *testing.T) {
	d, fake := withSpeech(t, true)
	settings := "[dictation]\nmodel = \"zorp/hears\"\nrecorder = [\"zorp\", \"--raw\"]\n"
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	var command []string
	var set config.DictationConfig
	d.opt.Record = func(own []string) (Recording, error) {
		command = own
		return fake.Record()
	}
	d.opt.Model = func(c config.DictationConfig) SpeechModel {
		set = c
		return fake
	}
	begin(t, d)
	if set.Model != "zorp/hears" || !slices.Equal(command, []string{"zorp", "--raw"}) {
		t.Errorf("the settings are not used: %+v, %q", set, command)
	}
}

func TestDictation(t *testing.T) {
	d, fake := withSpeech(t, true)
	if _, err := d.Finish(t.Context()); !errors.Is(err, ErrNotDictating) {
		t.Errorf("Finish() without a recording = %v", err)
	}
	begin(t, d)
	if _, err := d.Begin(); !errors.Is(err, ErrDictating) {
		t.Errorf("a second Begin() = %v", err)
	}
	fake.Say("  make it blue ")
	if said, err := d.Finish(t.Context()); err != nil || said != "make it blue" {
		t.Errorf("Finish() = %q, %v", said, err)
	}
	begin(t, d)
	d.Cancel()
	d.Cancel()
	if fake.Listening() {
		t.Error("the microphone is still on after Cancel")
	}
}

func TestDictationWithoutWords(t *testing.T) {
	d, fake := withSpeech(t, true)
	fake.Say(" ")
	begin(t, d)
	if _, err := d.Finish(t.Context()); !errors.Is(err, ErrNothingSaid) {
		t.Errorf("Finish() without words = %v", err)
	}
	broken := errors.New("the zorp broke")
	fake.Fail(broken)
	<-begin(t, d)
	if _, err := d.Finish(t.Context()); !errors.Is(err, broken) {
		t.Errorf("Finish() after a failure = %v", err)
	}
}

func TestSpeechModelIsLocal(t *testing.T) {
	var _ SpeechModel = (*llamacpp.Speech)(nil)
	t.Setenv("MUXON_HOME", t.TempDir())
	d := NewDictation(DictationOptions{})
	if _, err := d.Begin(); !errors.Is(err, ErrNoSpeechModel) {
		t.Errorf("Begin() = %v", err)
	}
	if _, err := d.Finish(context.Background()); !errors.Is(err, ErrNotDictating) {
		t.Errorf("Finish() = %v", err)
	}
}

func TestAddSaid(t *testing.T) {
	for prompt, want := range map[string]string{"": "blue", "make it": "make it blue", "make it ": "make it blue", "make it\n": "make it\nblue"} {
		if got := AddSaid(prompt, "blue"); got != want {
			t.Errorf("AddSaid(%q) = %q, want %q", prompt, got, want)
		}
	}
}
