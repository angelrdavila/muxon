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

func TestDictation(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	settings := "[dictation]\nmodel = \"zorp/hears\"\nrecorder = [\"zorp\", \"--raw\"]\n"
	if err := os.WriteFile(filepath.Join(os.Getenv("MUXON_HOME"), "config.toml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
	fake := testspeech.New()
	var command []string
	var set config.DictationConfig
	d := NewDictation(DictationOptions{
		Record: func(own []string) (Recording, error) {
			command = own
			return fake.Record()
		},
		Model: func(c config.DictationConfig) SpeechModel {
			set = c
			return fake
		},
	})
	if _, err := d.Begin(); !errors.Is(err, ErrNoSpeechModel) {
		t.Errorf("Begin() without a model = %v", err)
	}
	if offer, err := d.Offer(t.Context()); err != nil || !strings.Contains(offer, "zorp-hears (2.0 MB)") && !strings.Contains(offer, "zorp-hears (2 MB)") {
		t.Errorf("Offer() = %q, %v", offer, err)
	}
	var notes []string
	if err := d.SetUp(t.Context(), func(text string) { notes = append(notes, text) }); err != nil || len(notes) == 0 {
		t.Errorf("SetUp() = %v and says %q", err, notes)
	}
	if _, err := d.Finish(t.Context()); !errors.Is(err, ErrNotDictating) {
		t.Errorf("Finish() without a recording = %v", err)
	}
	if _, err := d.Begin(); err != nil {
		t.Fatal(err)
	}
	if set.Model != "zorp/hears" || !slices.Equal(command, []string{"zorp", "--raw"}) {
		t.Errorf("the settings are not used: %+v, %q", set, command)
	}
	if _, err := d.Begin(); !errors.Is(err, ErrDictating) {
		t.Errorf("a second Begin() = %v", err)
	}
	fake.Say("  make it blue ")
	if said, err := d.Finish(t.Context()); err != nil || said != "make it blue" {
		t.Errorf("Finish() = %q, %v", said, err)
	}

	if _, err := d.Begin(); err != nil {
		t.Fatal(err)
	}
	d.Cancel()
	d.Cancel()
	if fake.Listening() {
		t.Error("the microphone is still on after Cancel")
	}
	fake.Say(" ")
	if _, err := d.Begin(); err != nil {
		t.Fatal(err)
	}
	if _, err := d.Finish(t.Context()); !errors.Is(err, ErrNothingSaid) {
		t.Errorf("Finish() without words = %v", err)
	}
	broken := errors.New("the zorp broke")
	fake.Fail(broken)
	ended, err := d.Begin()
	if err != nil {
		t.Fatal(err)
	}
	<-ended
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
