package llamacpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// testSpeech is a Speech with a home and an engine of its own.
func testSpeech(t *testing.T, source string) *Speech {
	t.Helper()
	testEngine(t, testutil.LlamaWorks)
	s := NewSpeech(source, "")
	s.engine = newEngine(speechEngine)
	t.Cleanup(s.engine.Stop)
	return s
}

func TestSpeech(t *testing.T) {
	model := testutil.ModelFile(4096, nil)
	projector := testutil.ModelFile(1, map[string]string{"general.type": "mmproj"})
	hub := testutil.NewModelHub(t, map[string][]byte{
		"ggml-org/Qwen3-ASR-0.6B-GGUF/Qwen3-ASR-0.6B-Q8_0.gguf":        model,
		"ggml-org/Qwen3-ASR-0.6B-GGUF/Qwen3-ASR-0.6B-BF16.gguf":        model,
		"ggml-org/Qwen3-ASR-0.6B-GGUF/mmproj-Qwen3-ASR-0.6B-Q8_0.gguf": projector,
		"zorp/hears/zorp.gguf": model,
	})
	s := testSpeech(t, "")
	if s.Ready() {
		t.Error("the model is there before it is installed")
	}
	if name, size, err := s.Needs(t.Context()); err != nil || name != "Qwen3-ASR-0.6B-Q8_0" || size != int64(len(model)+len(projector)) {
		t.Errorf("Needs() = %q, %d, %v", name, size, err)
	}
	if err := s.Install(t.Context(), func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	hub.Files = nil
	if !s.Ready() {
		t.Error("the model is not ready without the hub")
	}
	if said, err := s.Text(t.Context(), []byte("RIFF")); err != nil || said != "heard by Qwen3-ASR-0.6B-Q8_0" {
		t.Errorf("Text() = %q, %v", said, err)
	}
	if inventory, err := newEngine("llamacpp").Inventory(); err != nil || len(inventory.Models) != 0 {
		t.Errorf("the speech model is among the chat models: %+v, %v", inventory, err)
	}
	if found, err := s.engine.Inventory(); err != nil || found.Models[0].Context != 4096 || found.Models[0].projector == "" {
		t.Errorf("the model runs as %+v, %v", found, err)
	}
	s.source = "zorp/hears"
	if s.Ready() {
		t.Error("another model counts as ready")
	}
}

func TestSpeechWithOwnFile(t *testing.T) {
	dir := t.TempDir()
	writeFiles(t, dir, map[string][]byte{"zorp.gguf": testutil.ModelFile(1, nil), "broken.gguf": testutil.ModelFile(1, nil)})
	s := testSpeech(t, filepath.Join(dir, "zorp.gguf"))
	if err := s.Install(t.Context(), func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if said, err := s.Text(t.Context(), nil); err != nil || said != "heard by zorp" {
		t.Errorf("Text() = %q, %v", said, err)
	}
	s.source = filepath.Join(dir, "broken.gguf")
	if err := s.Install(t.Context(), func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Text(t.Context(), nil); err == nil || !strings.Contains(err.Error(), "the file is damaged") {
		t.Errorf("a broken model gives %v", err)
	}
	if err := os.Remove(s.source); err != nil {
		t.Fatal(err)
	}
	if s.Ready() {
		t.Error("a model that is gone counts as ready")
	}
}

func TestSpeechModelsThatDoNotWork(t *testing.T) {
	testutil.NewModelHub(t, map[string][]byte{"zorp/many/a.gguf": nil, "zorp/many/b.gguf": nil})
	for source, want := range map[string]string{"zorp/many": "/zorp/many/resolve/main/a.gguf", "zorp/none": "Repository not found"} {
		if _, _, err := testSpeech(t, source).Needs(t.Context()); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v, want %q", source, err, want)
		}
	}
}
