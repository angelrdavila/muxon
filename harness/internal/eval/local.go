package eval

import (
	"cmp"
	"context"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/ollama"
)

const (
	// OllamaProvider is the name of the provider for local models.
	OllamaProvider = "ollama"
	// LocalTimeoutFactor gives models on this machine more time per trial.
	LocalTimeoutFactor = 4

	ollamaDefaultURL  = "http://localhost:11434"
	ollamaListTimeout = 3 * time.Second
	// localWindow is the largest context window used for a local model. A larger
	// one takes graphics memory from the model itself.
	localWindow = 32768
)

// OllamaURL returns the address of the Ollama server. It reads OLLAMA_HOST, as
// Ollama's own commands do.
func OllamaURL() string {
	host := strings.TrimRight(strings.TrimSpace(os.Getenv("OLLAMA_HOST")), "/")
	if host == "" {
		return ollamaDefaultURL
	}
	scheme, address, found := strings.Cut(host, "://")
	if !found {
		scheme, address = "http", host
	}
	name, port, _ := strings.Cut(address, ":")
	if strings.HasPrefix(address, "[") {
		return scheme + "://" + address
	}
	if port == "" && scheme == "http" {
		port = "11434"
	}
	if name == "" || name == "0.0.0.0" {
		name = "localhost"
	}
	if port == "" {
		return scheme + "://" + name
	}
	return scheme + "://" + name + ":" + port
}

// AddLocalModels adds the models installed in Ollama to m, at no cost. An error
// means that Ollama can't be reached, and leaves m without local models.
func AddLocalModels(ctx context.Context, m *config.Manifest) error {
	url := OllamaURL()
	ctx, cancel := context.WithTimeout(ctx, ollamaListTimeout)
	defer cancel()
	installed, err := ollama.NewClient(url, 0).ListModels(ctx)
	if err != nil {
		return fmt.Errorf("can't reach Ollama at %s; start it, or set OLLAMA_HOST: %w", url, err)
	}
	m.Providers[OllamaProvider] = config.ProviderDef{API: "ollama_chat", BaseURL: url, MaxConc: 1}
	for _, local := range installed {
		if _, err := m.ResolveModel(local.Name); err == nil {
			continue
		}
		model := config.ModelDef{ID: local.Name, Provider: OllamaProvider, Model: local.Name, Free: true}
		model.Capabilities.ContextWindow = min(cmp.Or(local.ContextWindow, localWindow), localWindow)
		if local.Tools {
			model.Capabilities.ToolProtocol = "native"
		}
		config.ApplyDefaults(&model.Capabilities)
		m.Models = append(m.Models, model)
	}
	return nil
}

// LoadLocalModel puts a local model in memory before a run, so loading it
// doesn't count against the first trial.
func LoadLocalModel(ctx context.Context, m *config.Manifest, model *config.ModelDef) error {
	client := ollama.NewClient(m.Providers[model.Provider].BaseURL, model.Capabilities.ContextWindow)
	if err := client.Load(ctx, model.Model); err != nil {
		return fmt.Errorf("load %s: %w", model.ID, err)
	}
	return nil
}
