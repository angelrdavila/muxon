package app

import (
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// info returns the settings of one provider.
func info(t *testing.T, id string) ProviderInfo {
	t.Helper()
	settings, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range settings.Providers {
		if p.ID == id {
			return p
		}
	}
	t.Fatalf("the settings have no provider %q", id)
	return ProviderInfo{}
}

func TestLoadSettings(t *testing.T) {
	t.Setenv("MY_OPENAI_KEY", "")
	setupProviders(t, `{"providers":{
		"zorp":{"base_url":"http://localhost:1/v1","title":"Zorp","api_key_env":"ZORP_KEY"},
		"openai":{"base_url":"https://api.openai.com/v1","api_key_env":"MY_OPENAI_KEY"}},
		"models":[{"id":"zorp-1","provider":"zorp","model":"one"}],"worker":"zorp-1","escalated":"gpt-6.2-sol"}`)
	storeKey(t, "zorp")
	settings, err := LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	choices := ProviderChoices()
	if len(settings.Providers) != len(choices) {
		t.Fatalf("%d providers, want the %d of the CLI", len(settings.Providers), len(choices))
	}
	for i, p := range settings.Providers {
		if p.ID != choices[i].ID || p.Title != choices[i].Title {
			t.Errorf("provider %d = %s, want %s as in the CLI", i, p.ID, choices[i].ID)
		}
	}
	if settings.Next != "zorp" {
		t.Errorf("new sessions start with %q, want the provider of the worker", settings.Next)
	}
	if settings.Worker != "zorp-1" || settings.Escalated != "gpt-6.2-sol" || !strings.HasSuffix(settings.Path, "catalog.json") {
		t.Errorf("worker %q, escalated %q, path %q", settings.Worker, settings.Escalated, settings.Path)
	}

	zorp, openAI := info(t, "zorp"), info(t, "openai")
	if zorp.Shipped || zorp.Own.Title != "Zorp" || zorp.KeyFrom != config.KeyInKeyring || !zorp.KeySaved {
		t.Errorf("zorp = %+v", zorp)
	}
	if !openAI.Shipped || openAI.Own.BaseURL != "" || openAI.Own.APIKeyEnv != "MY_OPENAI_KEY" || openAI.Defaults.APIKeyEnv != "OPENAI_API_KEY" || openAI.KeySaved {
		t.Errorf("openai = %+v, want only the changed variable as the user's own", openAI)
	}
	t.Setenv("ZORP_KEY", "from-env")
	if zorp := info(t, "zorp"); zorp.KeyFrom != config.KeyInEnv || !zorp.KeySaved {
		t.Errorf("with the variable: key from %q, saved %t", zorp.KeyFrom, zorp.KeySaved)
	}
	for id, want := range map[string]bool{"zorp": true, "openai": false, "ollama": true} {
		if got := info(t, id).Ready(); got != want {
			t.Errorf("Ready() of %s = %t, want %t", id, got, want)
		}
	}
	if local := info(t, "ollama"); !local.Local || !local.Shipped || local.KeyFrom != config.KeyNotFound {
		t.Errorf("ollama = %+v", local)
	}
}

func TestLoadSettingsWithABrokenCatalog(t *testing.T) {
	setupProviders(t, `{"providers":`)
	settings, err := LoadSettings()
	if err == nil || len(settings.Providers) == 0 {
		t.Errorf("%d providers, %v, want the shipped ones and an error", len(settings.Providers), err)
	}
}

func TestAddConnectAndRemoveAProvider(t *testing.T) {
	const key = "zorp-secret-key"
	url := serve(t, http.StatusOK, `{"data":[{"id":"org/one"},{"id":"org/two"}]}`)
	setupProviders(t, "")
	def := config.ProviderDef{BaseURL: url}
	for _, taken := range []string{"openai", "ollama"} {
		if err := AddProvider(taken, def); err == nil {
			t.Errorf("a second provider %q was added", taken)
		}
	}
	if err := AddProvider("zorp", def); err != nil {
		t.Fatal(err)
	}
	if err := AddProvider("zorp", def); err == nil {
		t.Error("the provider was added twice")
	}
	if err := SaveKey(t.Context(), "zorp", key); err != nil {
		t.Fatal(err)
	}

	conn, err := ConnectProvider(t.Context(), "zorp", "", ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if conn.ProviderID != "zorp" || conn.Model != "org/one" || config.LastProvider() != "zorp" {
		t.Errorf("connected %q of %q; remembered %q", conn.Model, conn.ProviderID, config.LastProvider())
	}
	model, err := conn.ModelDef("org/two")
	if err != nil || model.ID != "zorp/org/two" || model.Provider != "zorp" || conn.Model != "org/one" {
		t.Errorf("ModelDef() = %+v, %v; the connection uses %q", model, err, conn.Model)
	}

	if err := RemoveProvider(t.Context(), "zorp"); err != nil {
		t.Fatal(err)
	}
	if saved, _ := config.SavedProviderKey("zorp"); saved != "" || config.LastProvider() != "" {
		t.Errorf("after removing: key saved %t, last provider %q", saved != "", config.LastProvider())
	}
	if _, ok := FindProvider("zorp"); ok {
		t.Error("the removed provider is still offered")
	}
	if _, err := ConnectProvider(t.Context(), "zorp", key, ConnectOptions{}); err == nil {
		t.Error("connected to a removed provider")
	}
}

func TestErrorsDoNotRepeatTheKey(t *testing.T) {
	const key = "zorp-secret-key"
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		w.WriteHeader(http.StatusUnauthorized)
		_, _ = w.Write([]byte(`{"error":{"message":"no such key: ` + r.Header.Get("Authorization") + `"}}`))
	}))
	t.Cleanup(srv.Close)
	setupProviders(t, `{"providers":{"zorp":{"base_url":"`+srv.URL+`"}}}`)
	_, connectErr := ConnectProvider(t.Context(), "zorp", key, ConnectOptions{})
	_, serverErr := ConnectServer(t.Context(), DefaultServer, srv.URL, key)
	for _, err := range []error{connectErr, serverErr} {
		if err == nil || strings.Contains(err.Error(), key) || !strings.Contains(err.Error(), "no such key") {
			t.Errorf("error = %v, want the reason without the key", err)
		}
	}
}

func TestRefreshServerNeedsALogin(t *testing.T) {
	setupProviders(t, `{"providers":{"zorp":{"base_url":"http://localhost:1"}}}`)
	for _, name := range []string{"zorp", "gone"} {
		if _, _, err := RefreshServer(t.Context(), name); !errors.Is(err, ErrNoServer) {
			t.Errorf("RefreshServer(%q) = %v, want ErrNoServer", name, err)
		}
	}
}

func TestFindProviderPrefersTheID(t *testing.T) {
	setupProviders(t, `{"providers":{
		"aaa":{"base_url":"http://localhost:1","title":"zorp","order":-2},
		"zorp":{"base_url":"http://localhost:2","order":-1},
		"1":{"base_url":"http://localhost:3","order":9}}}`)
	for arg, want := range map[string]string{"zorp": "zorp", "1": "1", "2": "zorp", "ZORP": "aaa"} {
		if got := findProvider(t, arg); got.ID != want {
			t.Errorf("FindProvider(%q) = %q, want %q", arg, got.ID, want)
		}
	}
}
