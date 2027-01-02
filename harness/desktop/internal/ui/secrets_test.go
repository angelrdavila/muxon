package ui

import (
	"bytes"
	"log/slog"
	"reflect"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
)

func (w *testWindow) secretsPage() {
	w.t.Helper()
	w.click("settings-secrets")
	w.layout()
}

func (w *testWindow) wantSecret(want secret.Secret, value string) {
	w.t.Helper()
	got, err := app.FindSecret(want.Name)
	if err != nil {
		w.t.Fatal(err)
	}
	opened, err := secret.Open(got)
	if got.Entry = ""; !reflect.DeepEqual(got, want) || err != nil || opened.Reveal() != value {
		w.t.Errorf("saved %+v, %v, want %+v with the value that was typed", got, err, want)
	}
}

// openSecrets returns the page, and a check that neither the window nor the log shows a value.
func openSecrets(t *testing.T, values ...string) (w *testWindow, hidden func()) {
	t.Helper()
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })
	t.Cleanup(mask.Forget)
	w = openSettings(t, "")
	w.secretsPage()
	return w, func() {
		t.Helper()
		text := w.text() + w.said() + log.String()
		for _, value := range values {
			if secrettest.Shows(text, value) {
				t.Error("the window or the log shows a value")
			}
		}
	}
}

func TestAddASecretInTheSettings(t *testing.T) {
	const value = "window-value-zq41"
	useHome(t, "")
	w, hidden := openSecrets(t, value)
	if text := w.text(); !strings.Contains(text, "can do anything with it") || !strings.Contains(text, "muxon secrets add") {
		t.Errorf("the page does not say what a secret is:\n%s", text)
	}
	w.fill("settings-secret-name", "ZORP_TOKEN")
	w.press("settings-save")
	if got := w.said(); got != "Paste the value first" {
		t.Errorf("without a value it says %q", got)
	}
	w.fill("settings-key", "short")
	w.press("settings-save")
	if got := w.said(); !strings.Contains(got, "at least 8") {
		t.Errorf("for a short value it says %q", got)
	}
	w.settings.input("key", "").Set("")
	w.fill("settings-key", value)
	w.fill("settings-secret-about", "reads things")
	hidden()
	w.press("settings-save")
	if got := w.said(); !strings.Contains(got, "Saved ZORP_TOKEN") || w.settings.input("key", "").Get() != "" {
		t.Errorf("after saving it says %q, or it kept the value", got)
	}
	w.wantSecret(secret.Secret{Name: "ZORP_TOKEN", Description: "reads things", Commands: true}, value)
	if text := w.text(); !strings.Contains(text, "reads things · Commands that you allow") {
		t.Errorf("the page does not list it:\n%s", text)
	}
	hidden()
	w.fill("settings-key", value)
	w.click("settings-close")
	w.layout()
	if len(w.settings.typed) != 0 || len(w.settings.switches) != 0 {
		t.Error("the closed settings keep what was typed")
	}
}

func TestChangeASecretInTheSettings(t *testing.T) {
	const first, second = "window-value-zq42", "window-value-zq43"
	useHome(t, "")
	secrettest.Add(t, "ZORP_TOKEN", first)
	w, hidden := openSecrets(t, first, second)
	w.click("settings-secret-edit-0")
	w.layout()
	if w.settings.input("key", "").Get() != "" || !strings.Contains(w.text(), "can't show you the value") {
		t.Errorf("the page of the secret:\n%s", w.text())
	}
	want := secret.Secret{Name: "ZORP_TOKEN", Description: "for the test of ZORP_TOKEN"}
	w.click("settings-secret-commands")
	w.fill("settings-secret-sites", "nothing://x")
	w.press("settings-save")
	if got := w.said(); !strings.Contains(got, "can't be used") {
		t.Errorf("for a wrong website it says %q", got)
	}
	w.settings.input("sites", "").Set("")
	w.fill("settings-secret-sites", "example.com, http://localhost:3000")
	w.press("settings-save")
	want.Sites = []string{"https://example.com", "http://localhost:3000"}
	w.wantSecret(want, first)
	if text := w.text(); !strings.Contains(text, "https://example.com, http://localhost:3000") {
		t.Errorf("the page does not list the websites:\n%s", text)
	}
	w.click("settings-secret-edit-0")
	w.layout()
	w.fill("settings-key", second)
	w.press("settings-save")
	w.wantSecret(want, second)
	hidden()
	w.click("settings-secret-edit-0")
	w.layout()
	w.settings.input("sites", "").Set("")
	w.press("settings-save")
	want.Sites = nil
	w.wantSecret(want, second)

	w.click("settings-secret-remove-0")
	w.press("ask-1")
	if all, err := app.Secrets(); err != nil || len(all) != 0 || !strings.Contains(w.said(), "Removed ZORP_TOKEN") {
		t.Errorf("%d secrets are left, %v", len(all), err)
	}
}
