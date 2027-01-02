package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
	"github.com/angelrdavila/muxon/harness/internal/microphone"
)

// dictationLimit bounds the work on one recording, also on a slow computer that has to load the
// model first.
const dictationLimit = 10 * time.Minute

var (
	// ErrNoSpeechModel is returned by [Dictation.Begin] until [Dictation.SetUp] is done.
	ErrNoSpeechModel = errors.New("the speech model is not on this computer yet")
	// ErrDictating is returned by [Dictation.Begin] while muxon already listens or writes.
	ErrDictating = errors.New("muxon is already listening")
	// ErrNotDictating is returned by [Dictation.Finish] when muxon does not listen.
	ErrNotDictating = errors.New("muxon is not listening")
	// ErrNothingSaid means that there are no words in the recording.
	ErrNothingSaid = errors.New("muxon heard no words")
)

// Recording is sound that is being recorded.
type Recording interface {
	// Done is closed when the recording has ended, also when that was not asked for.
	Done() <-chan struct{}
	// Stop ends the recording and returns it as a WAV file.
	Stop() ([]byte, error)
}

// SpeechModel turns speech into text on this computer. [llamacpp.Speech] is one.
type SpeechModel interface {
	Ready() bool
	Needs(ctx context.Context) (name string, size int64, err error)
	Install(ctx context.Context, report func(llamacpp.Progress)) error
	Start(ctx context.Context) error
	Text(ctx context.Context, wav []byte) (string, error)
}

// DictationOptions replaces parts of [Dictation] in tests.
type DictationOptions struct {
	// Record starts a recording. Nil means the microphone.
	Record func(command []string) (Recording, error)
	// Model returns the model for the settings of the user. Nil means llama.cpp.
	Model func(config.DictationConfig) SpeechModel
}

// Dictation writes down what the user says, for the prompt. Everything happens on this
// computer: the sound goes to no provider and into no file. It is safe for concurrent use.
type Dictation struct {
	opt DictationOptions

	mu        sync.Mutex
	recording Recording
	writing   bool
}

// NewDictation returns a Dictation that does not listen.
func NewDictation(opt DictationOptions) *Dictation {
	if opt.Record == nil {
		opt.Record = func(command []string) (Recording, error) { return microphone.Start(command) }
	}
	if opt.Model == nil {
		opt.Model = func(c config.DictationConfig) SpeechModel { return llamacpp.NewSpeech(c.Model, c.Prompt) }
	}
	return &Dictation{opt: opt}
}

func (d *Dictation) model() (SpeechModel, config.DictationConfig, error) {
	user, err := config.LoadUserConfig()
	if err != nil {
		return nil, config.DictationConfig{}, fmt.Errorf("read config.toml: %w", err)
	}
	return d.opt.Model(user.Dictation), user.Dictation, nil
}

// Offer says what [Dictation.SetUp] downloads, to ask the user.
func (d *Dictation) Offer(ctx context.Context) (string, error) {
	model, _, err := d.model()
	if err != nil {
		return "", err
	}
	name, size, err := model.Needs(ctx)
	if err != nil {
		return "", fmt.Errorf("look for the speech model: %w", err)
	}
	if size > 0 {
		name += " (" + Size(size) + ")"
	}
	return "Dictation works on this computer, and what you say never leaves it. It needs the speech model " + name +
		", and llama.cpp to run it. muxon downloads what is missing, once.", nil
}

// SetUp gets the speech model and the program that runs it. report gets a text about a
// download now and then, from one goroutine at a time.
func (d *Dictation) SetUp(ctx context.Context, report func(text string)) error {
	model, _, err := d.model()
	if err != nil {
		return err
	}
	return model.Install(ctx, reportProgress(report))
}

// Begin starts to listen. Call [Dictation.Finish] or [Dictation.Cancel] after it. The channel
// is closed when the recording ends on its own, because it is too long or failed. Finish then
// returns what there is.
func (d *Dictation) Begin() (ended <-chan struct{}, err error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.recording != nil || d.writing {
		return nil, ErrDictating
	}
	model, user, err := d.model()
	if err != nil {
		return nil, err
	}
	if !model.Ready() {
		return nil, ErrNoSpeechModel
	}
	recording, err := d.opt.Record(user.Recorder)
	if err != nil {
		return nil, err
	}
	d.recording = recording
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), dictationLimit)
		defer cancel()
		if err := model.Start(ctx); err != nil {
			slog.Warn("the speech model is not ready ahead of time", "err", err)
		}
	}()
	return recording.Done(), nil
}

// Finish stops listening and returns what the user said.
func (d *Dictation) Finish(ctx context.Context) (string, error) {
	d.mu.Lock()
	recording := d.recording
	d.recording = nil
	d.writing = recording != nil
	d.mu.Unlock()
	if recording == nil {
		return "", ErrNotDictating
	}
	defer func() {
		d.mu.Lock()
		defer d.mu.Unlock()
		d.writing = false
	}()
	wav, err := recording.Stop()
	if err != nil {
		return "", err
	}
	model, _, err := d.model()
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, dictationLimit)
	defer cancel()
	said, err := model.Text(ctx, wav)
	if err == nil && strings.TrimSpace(said) == "" {
		err = ErrNothingSaid
	}
	return strings.TrimSpace(said), err
}

// Cancel stops listening and forgets what the user said. It does nothing if muxon does not
// listen.
func (d *Dictation) Cancel() {
	d.mu.Lock()
	recording := d.recording
	d.recording = nil
	d.mu.Unlock()
	if recording != nil {
		_, _ = recording.Stop() // The user does not want it.
	}
}

// AddSaid returns the text of the prompt with what the user said after it.
func AddSaid(prompt, said string) string {
	if last, _ := utf8.DecodeLastRuneInString(prompt); prompt == "" || unicode.IsSpace(last) {
		return prompt + said
	}
	return prompt + " " + said
}
