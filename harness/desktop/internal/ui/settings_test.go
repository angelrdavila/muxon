package ui

import (
	"bytes"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

const goodKey = "good-zorp-key"

// serveModels is a provider and a muxon-server that takes goodKey and repeats another
// one in its error.
func serveModels(t *testing.T) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch key := strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "); {
		case key != goodKey:
			w.WriteHeader(http.StatusUnauthorized)
			fmt.Fprintf(w, `{"error":{"message":"wrong key: %s"}}`, key)
		case strings.HasSuffix(r.URL.Path, "/models"):
			fmt.Fprint(w, `{"data":[{"id":"org/one"},{"id":"org/two"},{"id":"org/two"},{"id":"vectors","type":"embedding"}],"muxon_server":{}}`)
		default:
			fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
		}
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

// useHome sets up an own home folder with that catalog.json, and keys in memory.
func useHome(t *testing.T, catalog string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("MUXON_OPENCODE_AUTH", filepath.Join(home, "none.json"))
	shipped, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, def := range shipped.Providers {
		if def.APIKeyEnv != "" {
			t.Setenv(def.APIKeyEnv, "")
		}
	}
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	if catalog == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
}

func zorp(url string) string {
	return `{"providers":{"zorp":{"base_url":"` + url + `/v1","title":"Zorp"}}}`
}

// openSettings returns a window that shows the settings of a provider, or its first
// page for "".
func openSettings(t *testing.T, provider string) *testWindow {
	t.Helper()
	w := open(t, Options{Version: "test"})
	w.click("settings-open")
	w.ready()
	if provider != "" {
		w.settings.turnTo(page{provider: provider})
		w.layout()
	}
	return w
}

func (w *testWindow) ready() {
	w.t.Helper()
	w.wait("end of the work", func() bool { return w.settings.ready.Get() && !w.settings.listing })
}

func (w *testWindow) said() string { return w.settings.said.Get() }

// fill types text into a field after what it has.
func (w *testWindow) fill(id, text string) {
	w.t.Helper()
	if err := w.ui.Focus(id); err != nil {
		w.t.Fatal(err)
	}
	w.ui.TextInput(text)
	w.layout()
}

// pick chooses the first model that has these words in its name.
func (w *testWindow) pick(id, words string) {
	w.t.Helper()
	w.fill(id+"::input", words)
	w.ui.KeyDown(fluidui.KeyDown, false)
	w.ui.KeyDown(fluidui.KeyEnter, false)
	w.layout()
}

// press clicks and waits for the work that it starts.
func (w *testWindow) press(id string) {
	w.t.Helper()
	w.click(id)
	w.ready()
}

func (w *testWindow) provider(id string) app.ProviderInfo {
	w.t.Helper()
	found, err := app.LoadSettings()
	if err != nil {
		w.t.Fatal(err)
	}
	for _, p := range found.Providers {
		if p.ID == id {
			return p
		}
	}
	w.t.Fatalf("there is no provider %q", id)
	return app.ProviderInfo{}
}

func TestSettingsListTheProvidersOfTheCLI(t *testing.T) {
	useHome(t, `{"providers":{"zorp":{"base_url":"http://localhost:1/v1","title":"Zorp"},"lan":{"base_url":"http://10.0.0.9/v1","api":"zorp_chat"}}}`)
	if err := config.StoreProviderKey("zorp", goodKey); err != nil {
		t.Fatal(err)
	}
	w := openSettings(t, "")
	want := app.ProviderChoices()
	if len(want) < 3 || w.settings.list.Count() != len(want) {
		t.Fatalf("%d providers, want the %d of the CLI", w.settings.list.Count(), len(want))
	}
	for i, choice := range want {
		if got := w.settings.describeProvider(i); !strings.HasPrefix(got, choice.Title+", ") {
			t.Errorf("row %d = %q, want %s as in the CLI", i, got, choice.Title)
		}
		w.settings.selectProvider(i)
		w.layout()
		if text := w.text(); w.settings.at.provider != choice.ID || !strings.Contains(text, choice.ID+" · ") || strings.Contains(text, goodKey) {
			t.Errorf("the page of %s shows:\n%s", choice.ID, text)
		}
	}
	w.settings.turnTo(page{provider: "lan"})
	w.layout()
	if text, api := w.text(), w.settings.input("api", "").Get(); !strings.Contains(text, clearWarning) || api != "zorp_chat" {
		t.Errorf("the protocol is %q, or the page has no warning about plain http:\n%s", api, text)
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestConnectInTheSettings(t *testing.T) {
	useHome(t, zorp(serveModels(t)))
	var log bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&log, nil)))
	t.Cleanup(func() { slog.SetDefault(old) })

	w := openSettings(t, "zorp")
	w.press("settings-connect")
	if got := w.said(); got != "Paste a key first" {
		t.Errorf("without a key it says %q", got)
	}
	const badKey = "bad-zorp-key"
	w.fill("settings-key", badKey)
	if text := w.text(); strings.Contains(text, badKey) {
		t.Errorf("the window shows the key:\n%s", text)
	}
	w.press("settings-connect")
	if got := w.said(); !strings.Contains(got, "wrong key") || strings.Contains(got, badKey) {
		t.Errorf("after a wrong key it says %q", got)
	}

	w.settings.input("key", "").Set("")
	w.fill("settings-key", goodKey)
	w.ui.KeyDown(fluidui.KeyEnter, false)
	w.layout()
	w.ready()
	if got := w.said(); got != "Connected to Zorp with org/one. New chats start with it." {
		t.Fatalf("after connecting it says %q", got)
	}
	if saved, err := config.SavedProviderKey("zorp"); err != nil || saved != goodKey || w.settings.typedKey() != "" {
		t.Errorf("the key is saved: %t, %v; %d characters are still typed", saved == goodKey, err, len(w.settings.typedKey()))
	}
	if got := w.settings.modelNames(); len(got) != 1 || got[0].Value != "org/two" {
		t.Errorf("other models = %v", got)
	}
	w.pick("settings-model", "two")
	w.ready()
	if got := config.LastModel(); got != "org/two" || !strings.Contains(w.said(), "org/two") {
		t.Errorf("chose %q, and it says %q", got, w.said())
	}

	if got := w.settings.connection(); got.ProviderID != "zorp" || got.Model != "org/two" {
		t.Errorf("the settings use %s of %s", got.Model, got.ProviderID)
	}
	catalog, err := os.ReadFile(w.settings.found.Path)
	if err != nil {
		t.Fatal(err)
	}
	for place, text := range map[string]string{"log": log.String(), "window": w.text(), "catalog.json": string(catalog)} {
		if strings.Contains(text, badKey) || strings.Contains(text, goodKey) {
			t.Errorf("the %s has a key:\n%s", place, text)
		}
	}
	if !strings.Contains(log.String(), "wrong key") {
		t.Error("the log does not have the failed connection")
	}

	w.click("settings-key-remove")
	w.press("ask-1")
	if saved, _ := config.SavedProviderKey("zorp"); saved != "" || w.provider("zorp").KeySaved {
		t.Error("the key is still saved")
	}
}

func TestConnectChangesTheOpenChat(t *testing.T) {
	useHome(t, zorp(serveModels(t)))
	w := open(t, Options{Version: "test"})
	w.show(newSession(t, scripted.New(scripted.FixtureFix())))
	w.click("settings-open")
	w.ready()
	w.settings.turnTo(page{provider: "zorp"})
	w.layout()
	w.fill("settings-key", goodKey)
	w.press("settings-connect")
	if got := w.chat.session.Connection(); got.ProviderID != "zorp" || got.Model != "org/one" || w.chat.connecting != "" {
		t.Errorf("the chat uses %s of %q, connecting to %q; it says %q", got.Model, got.ProviderID, w.chat.connecting, w.said())
	}
	if w.main() {
		t.Error("the chat is shown behind the settings")
	}
	w.click("settings-close")
	w.layout()
	if !w.main() || w.ui.Focused() != "prompt::input" || !strings.Contains(w.text(), "org/one") {
		t.Errorf("after closing the settings the focus is on %q:\n%s", w.ui.Focused(), w.text())
	}
}

// main reports whether the chat is on the screen.
func (w *testWindow) main() bool {
	return slices.ContainsFunc(w.ui.AccessibilityTree(), func(node fluidui.AccessibilityNode) bool { return node.WidgetID == "prompt::input" })
}

func TestClosedSettingsForgetTheKey(t *testing.T) {
	useHome(t, zorp("http://localhost:1"))
	w := openSettings(t, "zorp")
	w.fill("settings-key", goodKey)
	w.click("settings-close")
	w.click("settings-open")
	w.ready()
	if got := w.settings.typedKey(); got != "" {
		t.Errorf("%d characters are still typed", len(got))
	}
}

func TestAddChangeAndRemoveAProvider(t *testing.T) {
	useHome(t, "")
	w := openSettings(t, "")
	w.click("settings-add")
	w.fill("settings-field-id", "openai")
	w.fill("settings-field-base_url", "http://localhost:1/v1")
	w.press("settings-save")
	if got := w.said(); !strings.Contains(got, "already has a provider") {
		t.Errorf("a second openai: it says %q", got)
	}
	w.settings.input("id", "").Set("zorp")
	w.press("settings-save")
	if p := w.provider("zorp"); p.Def.BaseURL != "http://localhost:1/v1" || w.settings.at.provider != "zorp" {
		t.Fatalf("added %+v, and the page is %v; it says %q", p.Def, w.settings.at, w.said())
	}

	w.fill("settings-field-title", "Zorp")
	w.settings.input("api", "").Set("anthropic_messages")
	w.press("settings-save")
	if p := w.provider("zorp"); p.Title != "Zorp" || p.Def.API != "anthropic_messages" || p.Def.BaseURL != "http://localhost:1/v1" {
		t.Errorf("after saving: %+v; it says %q", p.Def, w.said())
	}
	w.fill("settings-field-order", "first")
	w.press("settings-save")
	if got := w.said(); !strings.Contains(got, "whole number") {
		t.Errorf("a wrong position: it says %q", got)
	}

	w.fill("settings-key", goodKey)
	w.press("settings-key-save")
	if !w.provider("zorp").KeySaved {
		t.Errorf("the key is not saved; it says %q", w.said())
	}
	w.click("settings-remove")
	w.press("ask-0")
	w.provider("zorp")
	w.click("settings-remove")
	w.press("ask-1")
	if saved, _ := config.SavedProviderKey("zorp"); saved != "" || w.settings.list.Count() != len(app.ProviderChoices()) || strings.Contains(w.text(), "zorp ·") {
		t.Errorf("after removing it, the key is saved: %t; the window shows:\n%s", saved != "", w.text())
	}
	if len(w.problems()) > 0 {
		t.Errorf("errors: %v", w.problems())
	}
}

func TestResetAShippedProvider(t *testing.T) {
	useHome(t, "")
	shipped, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	var id string
	for name, def := range shipped.Providers {
		if def.BaseURL != "" {
			id = name
		}
	}
	w := openSettings(t, id)
	w.fill("settings-field-base_url", "https://proxy.example.com/v1")
	w.press("settings-save")
	if p := w.provider(id); p.Def.BaseURL != "https://proxy.example.com/v1" || p.Def.APIKeyEnv != shipped.Providers[id].APIKeyEnv {
		t.Errorf("after saving: %+v; it says %q", p.Def, w.said())
	}
	w.click("settings-reset")
	w.press("ask-1")
	if p := w.provider(id); p.Def.BaseURL != shipped.Providers[id].BaseURL || w.settings.input("base_url", "").Get() != "" {
		t.Errorf("after the reset: %+v; it says %q", p.Def, w.said())
	}
}

func TestMuxonServerInTheSettings(t *testing.T) {
	useHome(t, "")
	base := serveModels(t)
	w := openSettings(t, "")
	w.click("settings-server")
	w.fill("settings-field-address", base)
	w.press("settings-server-connect")
	if got := w.said(); !strings.Contains(got, "key that IT gave you") {
		t.Errorf("without a key it says %q", got)
	}
	w.fill("settings-key", goodKey)
	w.press("settings-server-connect")
	p := w.provider(app.DefaultServer)
	if !p.Def.MuxonServer || !p.KeySaved || w.settings.found.Next != app.DefaultServer || w.settings.at.provider != app.DefaultServer {
		t.Fatalf("logged in to %+v; it says %q", p, w.said())
	}
	w.press("settings-server-refresh")
	if got := w.said(); !strings.HasPrefix(got, "The server allows ") {
		t.Errorf("after reading the models it says %q", got)
	}
	w.click("settings-remove")
	w.press("ask-1")
	if saved, _ := config.SavedProviderKey(app.DefaultServer); saved != "" || w.settings.list.Count() != len(app.ProviderChoices()) || w.settings.found.Next == app.DefaultServer {
		t.Errorf("after disconnecting, the key is saved: %t; it says %q", saved != "", w.said())
	}
}

func TestAskBeforePlainHTTP(t *testing.T) {
	useHome(t, "")
	w := openSettings(t, "")
	w.click("settings-server")
	w.fill("settings-field-address", "http://muxon.invalid")
	w.fill("settings-key", goodKey)
	w.click("settings-server-connect")
	w.layout()
	if !strings.Contains(w.text(), "Send the key without protection?") {
		t.Fatalf("it did not ask:\n%s", w.text())
	}
	w.press("ask-0")
	if saved, _ := config.SavedProviderKey(app.DefaultServer); saved != "" || w.said() != "" {
		t.Errorf("the key is saved: %t; it says %q", saved != "", w.said())
	}
}

func TestModelsForAllProviders(t *testing.T) {
	useHome(t, `{"providers":{"zorp":{"base_url":"http://localhost:1/v1"}},"models":[{"id":"z1","provider":"zorp","model":"org/one"}]}`)
	w := openSettings(t, "")
	w.click("settings-roles")
	w.pick("settings-field-worker", "zorp one")
	w.press("settings-save")
	catalog, err := config.LoadCatalog()
	if err != nil || catalog.Worker != "z1" || catalog.Escalated != "" {
		t.Errorf("worker %q, escalated %q, %v; it says %q", catalog.Worker, catalog.Escalated, err, w.said())
	}
}

func TestSettingsShowABrokenCatalog(t *testing.T) {
	useHome(t, `{"providers":`)
	w := openSettings(t, "")
	if got := w.said(); !strings.Contains(got, "catalog.json") || w.settings.list.Count() == 0 {
		t.Errorf("%d providers, and it says %q", w.settings.list.Count(), got)
	}
	w.press("settings-reset")
	w.press("ask-1")
	if got := w.said(); !strings.Contains(got, "catalog.json") {
		t.Errorf("after a change it says %q", got)
	}
	if data, _ := os.ReadFile(w.settings.found.Path); string(data) != `{"providers":` {
		t.Errorf("the broken file was changed to %s", data)
	}
}

func TestSettingsWrapTheirTexts(t *testing.T) {
	useHome(t, zorp("http://10.0.0.9"))
	w := openSettings(t, "zorp")
	const letter, line = 7.0, 18.0
	w.ui.MeasureWidget = func(widget *fluidui.Widget) (float64, float64) {
		return letter * float64(len([]rune(widget.Text))), line
	}
	old := screen
	t.Cleanup(func() { screen = old })
	for _, width := range []float64{1280, 760} {
		screen = fluidui.Rect{W: width, H: 820}
		w.layout()
		texts := 0
		for _, node := range w.ui.AccessibilityTree() {
			widget, ok := w.ui.Lookup(node.WidgetID)
			if !ok || widget.Kind != fluidui.TextKind || !strings.HasPrefix(widget.ID, "@settings-page/") {
				continue
			}
			texts++
			b := widget.Bounds
			if lines := letter * float64(len([]rune(widget.Text))) / b.W; b.H < line-1 || b.H < line*(lines-.5) {
				t.Errorf("at %v wide, %v by %v is too small for %q", width, b.W, b.H, widget.Text)
			}
		}
		if texts < 5 {
			t.Errorf("at %v wide the page has %d texts", width, texts)
		}
	}
}
