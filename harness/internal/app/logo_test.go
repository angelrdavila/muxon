package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestEveryLogoOfTheManifestIsShipped(t *testing.T) {
	setupProviders(t, `{}`)
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, choice := range providerChoices(manifest) {
		data, err := choice.Logo()
		if err != nil {
			t.Error(err)
		}
		if choice.Def.Logo != "" && !strings.Contains(string(data), "<svg") {
			t.Errorf("%s names the logo %q, which is no SVG", choice.ID, choice.Def.Logo)
		}
	}
}

func TestLogo(t *testing.T) {
	setupProviders(t, `{"providers":{
		"zorp":{"base_url":"http://localhost:1/v1","title":"Zorp","logo":"zorp.png"},
		"gateway":{"base_url":"http://localhost:2/v1","logo":"openai"},
		"plain":{"base_url":"http://localhost:3/v1"},
		"ollama":{"logo":"zorp.png"},
		"folder":{"base_url":"http://localhost:4/v1","logo":"."},
		"huge":{"base_url":"http://localhost:5/v1","logo":"huge.png"},
		"gone":{"base_url":"http://localhost:6/v1","title":"Gone","logo":"gone.png"}}}`)
	path, err := config.CatalogPath()
	if err != nil {
		t.Fatal(err)
	}
	for name, size := range map[string]int{"zorp.png": 4, "huge.png": maxLogoBytes + 1} {
		if err := os.WriteFile(filepath.Join(filepath.Dir(path), name), []byte(strings.Repeat("z", size)), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	shipped, err := info(t, "openai").Logo()
	if err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"zorp": "zzzz", "ollama": "zzzz", "gateway": string(shipped), "plain": ""} {
		if got, err := info(t, id).Logo(); err != nil || string(got) != want {
			t.Errorf("the logo of %s = %.20q, %v; want %.20q", id, got, err, want)
		}
	}
	for id, want := range map[string]string{"gone": "the logo of Gone can't be read", "folder": "is not a file", "huge": "larger than 1 MB"} {
		if got, err := info(t, id).Logo(); got != nil || err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("the logo of %s = %.20q, %v; want an error with %q", id, got, err, want)
		}
	}
	if own := info(t, "openai").Own.Logo; own != "" {
		t.Errorf("the shipped logo %q counts as the user's own", own)
	}
}
