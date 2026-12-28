package eval

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

func TestOllamaURL(t *testing.T) {
	for host, want := range map[string]string{
		"":                      "http://localhost:11434",
		"0.0.0.0":               "http://localhost:11434",
		":9000":                 "http://localhost:9000",
		"gpu-box":               "http://gpu-box:11434",
		"192.168.1.5:1234":      "http://192.168.1.5:1234",
		"https://ollama.test/":  "https://ollama.test",
		"http://localhost:8080": "http://localhost:8080",
		"[::1]:11434":           "http://[::1]:11434",
	} {
		t.Setenv("OLLAMA_HOST", host)
		if got := OllamaURL(); got != want {
			t.Errorf("OLLAMA_HOST=%q: %s, want %s", host, got, want)
		}
	}
}

func TestAddLocalModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(`{"models":[{"name":"big:30b","details":{"context_length":262144},"capabilities":["completion","tools"]},{"name":"tiny:1b","details":{"context_length":4096},"capabilities":["completion"]}]}`))
	}))
	t.Setenv("OLLAMA_HOST", srv.URL)
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddLocalModels(context.Background(), manifest); err != nil {
		t.Fatal(err)
	}
	big, err := SelectModel(manifest, ModelChoice{Provider: "ollama", Model: "big:30b"})
	if err != nil {
		t.Fatal(err)
	}
	if !big.Free || big.Capabilities.ContextWindow != 32768 || big.Capabilities.ToolProtocol != "native" {
		t.Errorf("big = %+v", big)
	}
	tiny, err := SelectModel(manifest, ModelChoice{Provider: "ollama", Model: "tiny:1b"})
	if err != nil {
		t.Fatal(err)
	}
	if tiny.Capabilities.ContextWindow != 4096 || tiny.Capabilities.ToolProtocol != "two_step" {
		t.Errorf("tiny = %+v", tiny)
	}
	if name, err := ProviderChoice(manifest, "tiny:1b"); err != nil || name != "ollama" {
		t.Errorf("ProviderChoice = %q, %v", name, err)
	}

	srv.Close()
	manifest, err = config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := AddLocalModels(context.Background(), manifest); err == nil || !strings.Contains(err.Error(), "can't reach Ollama") {
		t.Errorf("err = %v", err)
	}
}
