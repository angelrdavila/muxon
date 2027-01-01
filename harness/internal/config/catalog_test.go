package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestCatalogOverridesProviderBaseURL(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	catPath := filepath.Join(home, "catalog.json")
	cat := `{
  "providers": {
    "deepinfra": {
      "base_url": "https://custom.example/v1/openai",
      "api_key_env": "CUSTOM_KEY"
    }
  }
}`
	if err := os.WriteFile(catPath, []byte(cat), 0o644); err != nil {
		t.Fatal(err)
	}
	m, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	p := m.Providers["deepinfra"]
	if p.BaseURL != "https://custom.example/v1/openai" {
		t.Fatalf("base_url %q", p.BaseURL)
	}
	if p.APIKeyEnv != "CUSTOM_KEY" {
		t.Fatalf("api_key_env %q", p.APIKeyEnv)
	}
}

func TestCatalogSaysWhoSeesPictures(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	before, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	seen := func(m *Manifest, id string) string {
		model, err := m.ResolveModel(id)
		switch {
		case err != nil:
			t.Fatal(err)
		case model.Capabilities.Vision == nil:
			return "unknown"
		case *model.Capabilities.Vision:
			return "yes"
		}
		return "no"
	}
	if seen(before, "qwen4-35b") != "yes" || seen(before, "qwen3-32b") != "unknown" {
		t.Errorf("without a catalog: %s, %s", seen(before, "qwen4-35b"), seen(before, "qwen3-32b"))
	}
	cat := `{"models": [
  {"id": "qwen4-35b", "capabilities": {"vision": false}},
  {"id": "qwen3-32b", "capabilities": {"vision": true}},
  {"id": "qwen4-max", "capabilities": {"context_window": 1000}},
  {"id": "zorp", "provider": "deepinfra", "model": "zorp/zorp", "capabilities": {"vision": true}}
]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(cat), 0o600); err != nil {
		t.Fatal(err)
	}
	after, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"qwen4-35b": "no", "qwen3-32b": "yes", "qwen4-max": "yes", "zorp": "yes"} {
		if got := seen(after, id); got != want {
			t.Errorf("%s sees pictures: %s, want %s", id, got, want)
		}
	}
}

func TestCatalogGivesTheContextWindow(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	cat := `{"models": [
  {"id": "set", "provider": "zorp", "model": "a", "capabilities": {"context_window": 32768}},
  {"id": "unset", "provider": "zorp", "model": "b"}
]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(cat), 0o600); err != nil {
		t.Fatal(err)
	}
	m, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for id, assumed := range map[string]bool{"set": false, "unset": true, "qwen4-35b": false} {
		model, err := m.ResolveModel(id)
		if err != nil {
			t.Fatal(err)
		}
		if got := model.Capabilities.WindowAssumed; got != assumed {
			t.Errorf("WindowAssumed of %s = %t", id, got)
		}
	}
}
