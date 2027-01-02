package llamacpp

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

const (
	// DefaultSpeechModel writes down speech in 30 languages and is small enough for a computer
	// without a graphics card.
	DefaultSpeechModel = "ggml-org/Qwen3-ASR-0.6B-GGUF:Q8_0"

	// speechEngine is the engine for speech. It is not the name of a provider, which has no
	// spaces, so that its model is in no list of chat models and does not take their place in
	// memory.
	speechEngine = "speech to text"
	// speechFolder is where its models go, and speechFile names the one in use.
	speechFolder = "speech"
	speechFile   = "current.json"
	// maxTranscript bounds an answer.
	maxTranscript = 4 << 20
)

// Speech turns speech into text with a model on this computer.
type Speech struct {
	source, prompt string
	engine         *Engine
}

// NewSpeech returns a Speech with the model at source, which [Engine.Add] describes, but not
// the address of a server. Empty means [DefaultSpeechModel]. prompt goes to the model with
// each recording and may be empty.
func NewSpeech(source, prompt string) *Speech {
	return &Speech{source: cmp.Or(strings.TrimSpace(source), DefaultSpeechModel), prompt: prompt, engine: For(speechEngine)}
}

// speechModel is the speech model in use: what the user named, and the file it led to.
type speechModel struct {
	Source string `json:"source"`
	Path   string `json:"path"`
}

func readSpeechModel() (speechModel, error) {
	root, err := folder(speechFolder)
	if err != nil {
		return speechModel{}, err
	}
	data, err := os.ReadFile(filepath.Join(root, speechFile)) //nolint:gosec // G304: a file of muxon
	if errors.Is(err, os.ErrNotExist) {
		return speechModel{}, nil
	}
	if err != nil {
		return speechModel{}, err
	}
	var model speechModel
	if err := json.Unmarshal(data, &model); err != nil {
		return speechModel{}, nil // The model is then set up again, which writes the file.
	}
	return model, nil
}

func speechInventory() (Inventory, error) {
	current, err := readSpeechModel()
	if err != nil || current.Path == "" {
		return Inventory{}, err
	}
	entry, models := scanPath(current.Path)
	for i := range models {
		models[i].Context = DefaultContext
		if data, err := readMetadata(models[i].Path); err == nil && data.context > 0 {
			models[i].Context = min(DefaultContext, data.context)
		}
	}
	return Inventory{Models: models, Entries: []Entry{entry}}, nil
}

// model returns the model to use, or an error if it is not on this computer.
func (s *Speech) model() (Model, error) {
	current, err := readSpeechModel()
	if err != nil {
		return Model{}, err
	}
	if current.Source != s.source {
		return Model{}, errNoModels
	}
	inventory, err := speechInventory()
	if err != nil {
		return Model{}, err
	}
	for _, model := range inventory.Models {
		if model.Path == current.Path {
			return model, nil
		}
	}
	return Model{}, errNoModels
}

// Ready reports whether the model is on this computer.
func (s *Speech) Ready() bool {
	_, err := s.model()
	return err == nil
}

// Needs returns the name and size of the model that [Speech.Install] gets. Size is 0 if nobody
// knows it, or if the model is on this computer.
func (s *Speech) Needs(ctx context.Context) (name string, size int64, err error) {
	found, err := s.find(ctx)
	if err != nil {
		return "", 0, err
	}
	if found.download == nil {
		return stem(found.path), 0, nil
	}
	return found.download.name, found.download.size(), nil
}

func (s *Speech) find(ctx context.Context) (source, error) {
	found, err := s.engine.web.resolve(ctx, s.source)
	if choice, ok := errors.AsType[*ChoiceError](err); ok {
		names := make([]string, len(choice.Choices))
		for i, each := range choice.Choices {
			names[i] = each.Source
		}
		return source{}, fmt.Errorf("%w in ~/.muxon/config.toml, as model under [dictation]: %s", err, strings.Join(names, ", "))
	}
	if err == nil && found.address != "" {
		return source{}, fmt.Errorf("%s is the address of a server, but dictation needs a model that muxon runs on this computer", s.source)
	}
	return found, err
}

// Install gets llama.cpp and the model, as far as they are not on this computer yet.
func (s *Speech) Install(ctx context.Context, report func(Progress)) error {
	found, err := s.find(ctx)
	if err != nil {
		return err
	}
	if err := s.engine.install(ctx, true, report); err != nil {
		return err
	}
	path := found.path
	if found.download != nil {
		if path, err = s.engine.web.download(ctx, *found.download, speechFolder, report); err != nil {
			return err
		}
	}
	entry, models := scanPath(path)
	if len(models) == 0 {
		return fmt.Errorf("%s has no model that llama.cpp can run: %w", path, entry.Err)
	}
	root, err := folder(speechFolder)
	if err != nil {
		return err
	}
	data, err := json.Marshal(speechModel{Source: s.source, Path: models[0].Path})
	if err != nil {
		return err
	}
	if err := os.MkdirAll(root, 0o750); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(root, speechFile), data, 0o600)
}

// Start starts the server ahead of the first recording.
func (s *Speech) Start(ctx context.Context) error { return s.engine.Start(ctx) }

// speechPart is a part of a message to the model.
type speechPart struct {
	Type  string       `json:"type"`
	Text  string       `json:"text,omitempty"`
	Audio *speechAudio `json:"input_audio,omitempty"`
}

type speechAudio struct {
	Data   []byte `json:"data"`
	Format string `json:"format"`
}

// Text returns what is said in a WAV file. It is empty if that is nothing.
func (s *Speech) Text(ctx context.Context, wav []byte) (string, error) {
	model, err := s.model()
	if err != nil {
		return "", err
	}
	parts := []speechPart{{Type: "input_audio", Audio: &speechAudio{Data: wav, Format: "wav"}}}
	if s.prompt != "" {
		parts = append(parts, speechPart{Type: "text", Text: s.prompt})
	}
	body, err := json.Marshal(map[string]any{
		"model": model.Name, "temperature": 0, "messages": []any{map[string]any{"role": "user", "content": parts}},
	})
	if err != nil {
		return "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, BaseURL+"/chat/completions", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := s.engine.Transport().RoundTrip(req)
	if err != nil {
		return "", err
	}
	defer func() { _ = resp.Body.Close() }()
	answer, err := io.ReadAll(io.LimitReader(resp.Body, maxTranscript))
	if err != nil {
		return "", err
	}
	var got struct {
		Choices []struct{ Message struct{ Content string } }
		Error   struct{ Message string }
	}
	err = json.Unmarshal(answer, &got)
	switch {
	case resp.StatusCode != http.StatusOK:
		return "", fmt.Errorf("the speech model failed: %s", cmp.Or(got.Error.Message, resp.Status))
	case err != nil:
		return "", fmt.Errorf("the speech model gave no clear answer: %w", err)
	case len(got.Choices) == 0:
		return "", errors.New("the speech model gave no answer")
	}
	return strings.TrimSpace(got.Choices[0].Message.Content), nil
}
