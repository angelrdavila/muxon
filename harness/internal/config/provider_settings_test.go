package config

import (
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func writeCatalog(t *testing.T, catalog string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
}

func merged(t *testing.T) *Manifest {
	t.Helper()
	manifest, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	return manifest
}

func TestSaveProviderRefuses(t *testing.T) {
	const address = "https://zorp.example/v1"
	tests := []struct {
		name, id string
		own      ProviderDef
		want     string
	}{
		{"no id", "", ProviderDef{BaseURL: address}, "needs an id"},
		{"an id with a slash", "zorp/one", ProviderDef{BaseURL: address}, "spaces or slashes"},
		{"an id with a space", "zorp one", ProviderDef{BaseURL: address}, "spaces or slashes"},
		{"no address", "zorp", ProviderDef{}, "needs an address"},
		{"no scheme", "zorp", ProviderDef{BaseURL: "zorp.example"}, "must look like"},
		{"another scheme", "zorp", ProviderDef{BaseURL: "file:///etc/passwd"}, "must look like"},
		{"a login", "zorp", ProviderDef{BaseURL: "https://me:hunter2@zorp.example"}, "login"},
		{"a login in the other address", "zorp", ProviderDef{BaseURL: address, ResponsesURL: "https://me:hunter2@zorp.example"}, "login"},
		{"an unknown api", "zorp", ProviderDef{BaseURL: address, API: "zorp_chat"}, "zorp_chat"},
		{"a key for the variable", "zorp", ProviderDef{BaseURL: address, APIKeyEnv: "sk-hunter2"}, "not the key"},
		{"an unknown model", "zorp", ProviderDef{BaseURL: address, DefaultModel: "gone"}, "gone"},
		{"the model of another provider", "zorp", ProviderDef{BaseURL: address, DefaultModel: "gpt-6.2-sol"}, "belongs to openai"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			err := SaveProvider(tt.id, tt.own)
			if err == nil || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("SaveProvider(%q, %+v) = %v, want %q", tt.id, tt.own, err, tt.want)
			}
			if err != nil && strings.Contains(err.Error(), "hunter2") {
				t.Errorf("the error repeats a secret: %v", err)
			}
			if cat, _ := LoadCatalog(); len(cat.Providers) != 0 {
				t.Errorf("the refused provider is in the catalog: %+v", cat)
			}
		})
	}
}

func TestSaveAndRemoveProvider(t *testing.T) {
	writeCatalog(t, `{"providers":{"other":{"base_url":"http://localhost:1"}},"models":[{"id":"other-1","provider":"other","model":"o"}]}`)
	own := ProviderDef{BaseURL: " https://zorp.example/v1/ ", DefaultModel: "zorp/big", EscalatedModel: "gpt-6.2-sol", MaxConc: 3}
	big := ModelDef{ID: "zorp/big", Provider: "zorp", Model: "big"}
	for range 2 {
		if err := SaveProvider("zorp", own, big); err != nil {
			t.Fatal(err)
		}
	}
	if err := SaveRoles("zorp/big", "zorp/big"); err != nil {
		t.Fatal(err)
	}
	m := merged(t)
	if got := m.Providers["zorp"]; got.BaseURL != "https://zorp.example/v1" || got.MaxConc != 3 || got.EscalatedModel != "gpt-6.2-sol" {
		t.Errorf("saved provider = %+v", got)
	}
	if md, ok := m.DefaultModelFor("zorp"); !ok || md.Model != "big" || m.Roles["worker"].ModelID != "zorp/big" || m.Roles["escalated"].ModelID != "zorp/big" {
		t.Errorf("default model %+v, roles %+v", md, m.Roles)
	}
	if cat, _ := LoadCatalog(); len(cat.Models) != 2 {
		t.Errorf("models = %+v, want no duplicates", cat.Models)
	}

	if err := RemoveProvider("zorp"); err != nil {
		t.Fatal(err)
	}
	cat, err := LoadCatalog()
	if err != nil || len(cat.Providers) != 1 || len(cat.Models) != 1 || cat.Worker != "" || cat.Escalated != "" {
		t.Errorf("catalog after removing = %+v, %v, want only the other provider", cat, err)
	}
	if err := RemoveProvider("zorp"); err == nil {
		t.Error("a provider was removed twice")
	}
	if err := RemoveProvider("openai"); err == nil {
		t.Error("a provider that comes with muxon was removed")
	}
}

func TestResetProvider(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	before := merged(t).Providers["openai"]
	if err := SaveProvider("openai", ProviderDef{Title: "Zorp", API: "openai_responses"}); err != nil {
		t.Fatal(err)
	}
	if got := merged(t).Providers["openai"]; got.Title != "Zorp" || got.BaseURL != before.BaseURL {
		t.Errorf("changed provider = %+v", got)
	}
	if err := ResetProvider("openai"); err != nil {
		t.Fatal(err)
	}
	if got := merged(t).Providers["openai"]; got.Title != before.Title || got.API != before.API {
		t.Errorf("after the reset = %+v, want %+v", got, before)
	}
}

func TestSaveRolesNeedsKnownModels(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	if err := SaveRoles("gone", ""); err == nil {
		t.Error("an unknown worker was saved")
	}
	if err := SaveRoles("gone/big", "", ModelDef{ID: "gone/big", Provider: "gone", Model: "big"}); err == nil {
		t.Error("a worker without a provider was saved; no session could start with it")
	}
	if err := SaveRoles("", "zorp/big", ModelDef{ID: "zorp/big", Provider: "openai", Model: "big"}); err != nil {
		t.Fatal(err)
	}
	if m := merged(t); m.Roles["worker"].ModelID == "" || m.Roles["escalated"].ModelID != "zorp/big" {
		t.Errorf("roles = %+v, want the shipped worker and the chosen escalated model", m.Roles)
	}
}

func TestABrokenCatalogIsNotOverwritten(t *testing.T) {
	writeCatalog(t, `{"providers":`)
	if err := SaveProvider("zorp", ProviderDef{BaseURL: "http://localhost:1"}); err == nil || !strings.Contains(err.Error(), "catalog.json") {
		t.Errorf("SaveProvider() = %v, want an error that names the file", err)
	}
	path, _ := CatalogPath()
	if data, _ := os.ReadFile(path); string(data) != `{"providers":` {
		t.Errorf("the broken file was changed: %s", data)
	}
}

type lockedKeyring struct{ SecretStore }

func (lockedKeyring) Get(string, string) (string, error) {
	return "", errors.New("the keyring is locked")
}

func TestFindProviderKey(t *testing.T) {
	SetSecretStore(NewMemoryKeyring())
	t.Cleanup(func() { SetSecretStore(nil) })
	auth := filepath.Join(t.TempDir(), "auth.json")
	t.Setenv("MUXON_OPENCODE_AUTH", auth)
	find := func() string {
		key, source, err := FindProviderKey("ZORP_KEY", "zorp")
		if err != nil {
			t.Error(err)
		}
		return key + " " + string(source)
	}
	got := []string{find()}
	if err := os.WriteFile(auth, []byte(`{"zorp":{"key":"three"}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	got = append(got, find())
	if err := StoreProviderKey("zorp", "two"); err != nil {
		t.Fatal(err)
	}
	got = append(got, find())
	t.Setenv("ZORP_KEY", "one")
	got = append(got, find())
	if want := []string{" ", "three opencode", "two keyring", "one environment"}; !slices.Equal(got, want) {
		t.Errorf("keys = %q, want %q", got, want)
	}

	SetSecretStore(lockedKeyring{})
	if _, source, err := FindProviderKey("", "other"); source != KeyNotFound || err == nil || !strings.Contains(err.Error(), "locked") {
		t.Errorf("with a locked keyring: %q, %v", source, err)
	}
	if _, err := ResolveProviderKey("OTHER_KEY", "other"); err == nil || !strings.Contains(err.Error(), "OTHER_KEY") || !strings.Contains(err.Error(), "locked") {
		t.Errorf("ResolveProviderKey() = %v, want the variable and the reason", err)
	}
}

func TestChangeProvider(t *testing.T) {
	writeCatalog(t, `{"providers":{"zorp":{"base_url":"https://zorp.example/v1"}}}`)
	change := func(do func(*ProviderDef)) {
		t.Helper()
		if err := ChangeProvider("llamacpp", do); err != nil {
			t.Fatal(err)
		}
	}
	change(func(own *ProviderDef) { own.ModelPaths = []string{"/a", "/b"} })
	change(func(own *ProviderDef) { own.BaseURL = "http://localhost:1/v1" })
	got := merged(t).Providers["llamacpp"]
	if !slices.Equal(got.ModelPaths, []string{"/a", "/b"}) || got.BaseURL != "http://localhost:1/v1" || got.API != "llama_cpp" || got.Title != "llama.cpp" {
		t.Errorf("after two changes: %+v", got)
	}
	change(func(own *ProviderDef) { own.ModelPaths, own.BaseURL = nil, "" })
	catalog, err := LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	if _, left := catalog.Providers["llamacpp"]; left || catalog.Providers["zorp"].BaseURL == "" {
		t.Errorf("after taking everything back: %+v", catalog.Providers)
	}
}

func TestChangeProviderLeavesABrokenCatalogAlone(t *testing.T) {
	const broken = `{"providers":`
	writeCatalog(t, broken)
	if err := ChangeProvider("llamacpp", func(own *ProviderDef) { own.ModelPaths = []string{"/a"} }); err == nil {
		t.Error("a broken catalog.json was changed")
	}
	path, err := CatalogPath()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != broken {
		t.Errorf("catalog.json is now %q, %v", got, err)
	}
}
