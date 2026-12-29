package router

import (
	"fmt"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/anthropic"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/ollama"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/openai"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
)

// companyTimeout allows for a company's own GPUs, which can be slow and busy.
const companyTimeout = 10 * time.Minute

// NewProvider builds a provider client for a binding.
func NewProvider(b *Binding) (provider.Provider, error) {
	switch b.Provider.API {
	case "openai_chat", "openai_responses", "":
		key, err := config.ResolveProviderKey(b.Provider.APIKeyEnv, b.ProviderName)
		if err != nil {
			return nil, err
		}
		client := openai.NewClient(b.Provider.BaseURL, key)
		client.ResponsesModels, client.ResponsesURL = b.Provider.ResponsesModels, b.Provider.ResponsesURL
		if b.Provider.API == "openai_responses" {
			client.ResponsesModels = []string{openai.AllModels}
		}
		if b.Provider.SessionHeader != "" {
			client.Headers = map[string]string{b.Provider.SessionHeader: session.NewID()}
		}
		if b.Provider.MuxonServer {
			client.HTTPClient.Timeout = companyTimeout
		}
		return client, nil
	case "anthropic_messages":
		key, err := config.ResolveProviderKey(b.Provider.APIKeyEnv, b.ProviderName)
		if err != nil {
			return nil, err
		}
		return anthropic.NewClient(b.Provider.BaseURL, key), nil
	case "ollama_chat":
		return ollama.NewClient(b.Provider.BaseURL, b.Model.Capabilities.ContextWindow), nil
	default:
		return nil, fmt.Errorf("unsupported provider api %q", b.Provider.API)
	}
}

// NewProviderForRole resolves role and returns provider plus binding.
func NewProviderForRole(m *config.Manifest, role string, workerModelOverride string) (provider.Provider, *Binding, error) {
	var b *Binding
	var err error
	if role == "worker" {
		b, err = ResolveWorker(m, workerModelOverride)
	} else {
		b, err = ResolveRole(m, role)
	}
	if err != nil {
		return nil, nil, err
	}
	p, err := NewProvider(b)
	if err != nil {
		return nil, nil, err
	}
	return p, b, nil
}
