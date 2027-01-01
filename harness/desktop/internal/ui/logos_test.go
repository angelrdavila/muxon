package ui

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestLogos(t *testing.T) {
	useHome(t, `{"providers":{
		"zorp":{"base_url":"http://localhost:1/v1","title":"Zorp","logo":"zorp.svg"},
		"plain":{"base_url":"http://localhost:2/v1","title":"émile"},
		"text":{"base_url":"http://localhost:3/v1","title":"Text","logo":"catalog.json"},
		"gone":{"base_url":"http://localhost:4/v1","title":"Gone","logo":"gone.png"}}}`)
	catalog, err := config.CatalogPath()
	if err != nil {
		t.Fatal(err)
	}
	const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 24 24"><path d="M4 4h16v16H4z"/></svg>`
	if err := os.WriteFile(filepath.Join(filepath.Dir(catalog), "zorp.svg"), []byte(svg), 0o600); err != nil {
		t.Fatal(err)
	}
	settings, err := app.LoadSettings()
	if err != nil {
		t.Fatal(err)
	}
	found, failed := logos(settings.Providers)
	for _, p := range settings.Providers {
		drawn := found[p.ID].bitmap != nil
		if want := p.Def.Logo != "" && p.ID != "text" && p.ID != "gone"; drawn != want {
			t.Errorf("%s has a picture: %t, want %t; %v", p.ID, drawn, want, failed[p.ID])
		}
	}
	if len(failed) != 2 || !strings.Contains(failed["text"].Error(), "not a picture") || !strings.Contains(failed["gone"].Error(), "can't be read") {
		t.Errorf("failed = %v", failed)
	}
	for id, want := range map[string]string{"plain": "É", "gone": "G"} {
		if got := found[id].letter(); got != want {
			t.Errorf("the letter of %s is %q, want %q", id, got, want)
		}
	}
	if got := (logo{}).letter(); got != "?" {
		t.Errorf("without a title the letter is %q", got)
	}
}

func TestSettingsSayThatALogoIsMissing(t *testing.T) {
	useHome(t, `{"providers":{"gone":{"base_url":"http://localhost:4/v1","title":"Gone","logo":"gone.png"}}}`)
	w := open(t, Options{Version: "test"})
	w.click("settings-open")
	w.ready()
	w.settings.turnTo(page{provider: "gone"})
	w.layout()
	w.layout()
	if text := w.text(); !strings.Contains(text, "logo of Gone can't be read") {
		t.Errorf("the settings do not say that the logo is missing:\n%s", text)
	}
}
