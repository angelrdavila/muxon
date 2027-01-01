package router

import (
	"cmp"
	"fmt"
	"net/http"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/anthropic"
	"github.com/angelrdavila/muxon/harness/internal/provider/ollama"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/signin"
)

// ownTimeout allows for the hardware of a company or of the user, which can be slow and busy.
const ownTimeout = 10 * time.Minute

// NewProvider builds a provider client for a binding. A sign-in of the user comes before
// any key.
func NewProvider(b *Binding) (provider.Provider, error) {
	def := b.Provider
	transport, err := signedIn(b.ProviderName, &def)
	if err != nil {
		return nil, err
	}
	switch def.API {
	case "openai_chat", "openai_responses", "":
		key, err := keyUnless(transport, def, b.ProviderName)
		if err != nil {
			return nil, err
		}
		client := openai.NewClient(def.BaseURL, key)
		client.ResponsesModels, client.ResponsesURL = def.ResponsesModels, def.ResponsesURL
		if def.API == "openai_responses" {
			client.ResponsesModels = []string{openai.AllModels}
		}
		if def.SessionHeader != "" {
			client.Headers = map[string]string{def.SessionHeader: session.NewID()}
		}
		if def.MuxonServer {
			client.HTTPClient.Timeout = ownTimeout
		}
		if transport != nil {
			client.HTTPClient.Transport = transport
			client.StreamOnly, client.NoOutputLimit = def.SignIn.StreamOnly, def.SignIn.NoOutputLimit
		}
		return client, nil
	case "anthropic_messages":
		key, err := keyUnless(transport, def, b.ProviderName)
		if err != nil {
			return nil, err
		}
		client := anthropic.NewClient(def.BaseURL, key)
		if transport != nil {
			client.HTTPClient.Transport = transport
		}
		return client, nil
	case "ollama_chat":
		client := ollama.NewClient(def.BaseURL, b.Model.Capabilities.ContextWindow)
		if transport != nil {
			client.HTTPClient.Transport = transport
		}
		return client, nil
	case config.LlamaCppAPI:
		client := openai.NewClient(cmp.Or(def.BaseURL, llamacpp.BaseURL), "")
		client.HTTPClient.Timeout = ownTimeout
		if def.BaseURL == "" {
			client.HTTPClient.Transport = llamacpp.For(b.ProviderName).Transport()
		}
		return client, nil
	default:
		return nil, fmt.Errorf("unsupported provider api %q", def.API)
	}
}

// signedIn returns the transport for the user's sign-in to a provider, and changes def to
// what applies with it. Without a sign-in it returns nil.
func signedIn(providerID string, def *config.ProviderDef) (http.RoundTripper, error) {
	if def.SignIn == nil || def.SignIn.GivesKey() {
		return nil, nil
	}
	active, err := config.SignedIn(providerID)
	if err != nil {
		if key, _, _ := config.FindProviderKey(def.APIKeyEnv, providerID); key != "" {
			return nil, nil
		}
		return nil, err
	}
	if !active {
		return nil, nil
	}
	if own := def.SignIn.BaseURL; own != "" {
		def.BaseURL, def.ResponsesURL = own, ""
	}
	def.API = cmp.Or(def.SignIn.API, def.API)
	return signin.NewTransport(providerID, cmp.Or(def.Title, providerID), def.BaseURL, *def.SignIn)
}

func keyUnless(transport http.RoundTripper, def config.ProviderDef, providerID string) (string, error) {
	if transport != nil {
		return "", nil
	}
	return config.ResolveProviderKey(def.APIKeyEnv, providerID)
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
