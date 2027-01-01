package router

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/anthropic"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
)

func TestWorkerProviderSendsBoundModelID(t *testing.T) {
	t.Setenv("TEST_API_KEY", "secret-not-logged")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		var req struct {
			Model string `json:"model"`
		}
		_ = json.Unmarshal(body, &req)
		if req.Model != "sku/worker-1" {
			t.Errorf("model %q", req.Model)
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":""},"finish_reason":"stop"}],"usage":{"prompt_tokens":1,"completion_tokens":1}}`))
	}))
	defer srv.Close()

	m := &config.Manifest{
		Providers: map[string]config.ProviderDef{
			"p": {BaseURL: srv.URL, APIKeyEnv: "TEST_API_KEY"},
		},
		Roles: map[string]config.RoleDef{
			"worker": {ModelID: "w"},
		},
		Models: []config.ModelDef{{
			ID: "w", Provider: "p", Model: "sku/worker-1",
		}},
	}
	p, b, err := NewProviderForRole(m, "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	if b.Model.Model != "sku/worker-1" {
		t.Fatal(b.Model.Model)
	}
	_, err = p.Complete(context.Background(), provider.Request{ModelID: b.Model.Model, Messages: []provider.Message{{Role: "user", Content: "hi"}}})
	if err != nil {
		t.Fatal(err)
	}
}

func TestProviderSetsSessionHeader(t *testing.T) {
	t.Setenv("TEST_API_KEY", "secret-not-logged")
	m := &config.Manifest{
		Providers: map[string]config.ProviderDef{
			"opencode-go": {BaseURL: "https://example.com/v1", APIKeyEnv: "TEST_API_KEY", SessionHeader: "x-opencode-session"},
		},
		Roles: map[string]config.RoleDef{
			"worker": {ModelID: "kimi"},
		},
		Models: []config.ModelDef{{
			ID: "kimi", Provider: "opencode-go", Model: "kimi-k2.7-code",
		}},
	}
	p, _, err := NewProviderForRole(m, "worker", "")
	if err != nil {
		t.Fatal(err)
	}
	client, ok := p.(*openai.Client)
	if !ok {
		t.Fatalf("provider type %T", p)
	}
	if client.Headers["x-opencode-session"] == "" {
		t.Fatal("missing x-opencode-session")
	}
}

func TestAnthropicModelUsesMessagesAPI(t *testing.T) {
	t.Setenv("ANTHROPIC_API_KEY", "test-key")
	m, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	p, b, err := NewProviderForRole(m, "worker", "claude-haiku-5-5")
	if err != nil {
		t.Fatal(err)
	}
	client, ok := p.(*anthropic.Client)
	if !ok {
		t.Fatalf("provider type %T", p)
	}
	if client.BaseURL != "https://api.anthropic.com" || b.Model.Model != "claude-haiku-5-5" {
		t.Fatalf("base url %q, model %q", client.BaseURL, b.Model.Model)
	}
}

func TestResponsesAPIComesFromTheManifest(t *testing.T) {
	t.Setenv("TEST_API_KEY", "k")
	for _, tt := range []struct {
		name string
		def  config.ProviderDef
		want []string
	}{
		{name: "chat", def: config.ProviderDef{API: "openai_chat"}},
		{name: "some models", def: config.ProviderDef{ResponsesModels: []string{"new-*"}}, want: []string{"new-*"}},
		{name: "every model", def: config.ProviderDef{API: "openai_responses"}, want: []string{openai.AllModels}},
	} {
		tt.def.APIKeyEnv = "TEST_API_KEY"
		p, err := NewProvider(&Binding{ProviderName: "mine", Provider: tt.def, Model: &config.ModelDef{}})
		if err != nil {
			t.Fatal(err)
		}
		if got := p.(*openai.Client).ResponsesModels; !slices.Equal(got, tt.want) {
			t.Errorf("%s: ResponsesModels = %q, want %q", tt.name, got, tt.want)
		}
	}
}

func TestNewProviderSpeaksEveryAPI(t *testing.T) {
	t.Setenv("ZORP_KEY", "key")
	for _, api := range config.ProviderAPIs {
		def := config.ProviderDef{API: api, BaseURL: "http://localhost:1", APIKeyEnv: "ZORP_KEY"}
		if _, err := NewProvider(&Binding{ProviderName: "zorp", Provider: def, Model: &config.ModelDef{}}); err != nil {
			t.Errorf("NewProvider(%s) = %v", api, err)
		}
	}
}
