package ui

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// servers are fake providers that keep what they were asked. The first part of the path
// is the provider.
type servers struct {
	url    string
	models map[string][]string

	mu    sync.Mutex
	asked []string
	// held keeps the requests for a model waiting until it is closed.
	held chan struct{}
}

// hold keeps the requests for a model waiting until release, or the end of the test.
func (s *servers) hold(t *testing.T) (release func()) {
	t.Helper()
	held := make(chan struct{})
	s.mu.Lock()
	s.held = held
	s.mu.Unlock()
	release = sync.OnceFunc(func() { close(held) })
	t.Cleanup(release)
	return release
}

func (s *servers) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, call, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	var body struct{ Model string }
	if r.Method == http.MethodPost {
		_ = json.NewDecoder(r.Body).Decode(&body)
	}
	s.mu.Lock()
	s.asked = append(s.asked, strings.TrimSpace(id+" "+call+" "+body.Model))
	held := s.held
	s.mu.Unlock()
	switch {
	case id == "broken":
		w.WriteHeader(http.StatusUnauthorized)
		fmt.Fprintf(w, `{"error":{"message":"wrong key: %s"}}`, strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer "))
	case r.URL.Path == "/api/tags":
		var models []map[string]string
		for _, name := range s.models["ollama"] {
			models = append(models, map[string]string{"name": name})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": models})
	case r.Method == http.MethodGet:
		models := []map[string]string{}
		for _, name := range s.models[id] {
			models = append(models, map[string]string{"id": name})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": models})
	default:
		if held != nil {
			<-held
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}
}

// requests returns what was asked since the last call.
func (s *servers) requests() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	asked := s.asked
	s.asked = nil
	return asked
}

// serveAll sets up a home with several providers: two that have a model of the same
// name, one with a wrong key, one without a key, and a server on this computer.
func serveAll(t *testing.T) *servers {
	t.Helper()
	s := &servers{models: map[string][]string{
		"zorp": {"org/one", "org/two"}, "lan": {"org/one"}, "ollama": {"tiny:1b"},
	}}
	srv := httptest.NewServer(s)
	t.Cleanup(srv.Close)
	s.url = srv.URL
	useHome(t, strings.ReplaceAll(`{"providers":{
		"zorp":{"base_url":"URL/zorp","title":"Zorp","order":1},
		"lan":{"base_url":"URL/lan","title":"Office LAN","order":2},
		"broken":{"base_url":"URL/broken","title":"Broken","order":3},
		"keyless":{"base_url":"URL/keyless","title":"Keyless","order":4}},
		"models":[
		{"id":"z1","provider":"zorp","model":"org/one","input_per_m":1,"output_per_m":2},
		{"id":"l1","provider":"lan","model":"org/one","free":true},
		{"id":"b1","provider":"broken","model":"org/bad"},
		{"id":"k1","provider":"keyless","model":"org/locked"}]}`, "URL", srv.URL))
	t.Setenv("OLLAMA_HOST", srv.URL)
	for _, id := range []string{"zorp", "lan", "broken"} {
		if err := config.StoreProviderKey(id, "key-of-"+id); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// openChat returns a window with a chat that uses org/one of zorp. A p other than nil
// answers in place of zorp.
func openChat(t *testing.T, s *servers, p provider.Provider) *testWindow {
	t.Helper()
	conn, err := app.ConnectProvider(context.Background(), "zorp", "", app.ConnectOptions{Model: "org/one"})
	if err != nil {
		t.Fatal(err)
	}
	if p != nil {
		conn.Provider = p
	}
	s.requests()
	w := open(t, Options{Version: "test"})
	session := newSession(t, nil)
	session.SetConnection(conn)
	w.show(session)
	w.layout()
	return w
}

// openPicker opens the models and waits until every provider has answered.
func (w *testWindow) openPicker() {
	w.t.Helper()
	w.click("model")
	w.wait("models", func() bool {
		m := w.models
		return w.chat.picker.open && m.loaded && !m.listing && len(m.asking) == 0 && !m.refreshing && len(m.offers) > 0
	})
}

// chooseModel picks the best match for words in the open list.
func (w *testWindow) chooseModel(words string) {
	w.t.Helper()
	w.fill("model-list::input", words)
	w.ui.KeyDown(fluidui.KeyEnter, false)
	w.layout()
}

// offered are the models of the open list, as "provider/model" with %2F for a slash in
// the provider. Those of the providers that muxon ships are left out.
func (w *testWindow) offered() []string {
	w.t.Helper()
	list, err := w.ui.CommandState("model-list")
	if err != nil {
		w.t.Fatal(err)
	}
	return slices.DeleteFunc(slices.Clone(list.VisibleIDs), func(id string) bool {
		provider, _, _ := strings.Cut(id, "/")
		return shippedProvider(w.t, provider)
	})
}

func shippedProvider(t *testing.T, id string) bool {
	t.Helper()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	_, shipped := manifest.Providers[id]
	return shipped
}

// agree checks that the picker and the settings show the same model.
func (w *testWindow) agree(picker, status, settings string) {
	w.t.Helper()
	w.layout()
	if got := w.widget("model").Text; got != picker {
		w.t.Errorf("the picker shows %q, want %q", got, picker)
	}
	if got := w.models.using.Get(); !strings.HasPrefix(got, settings) {
		w.t.Errorf("the settings say %q, want %q", got, settings)
	}
}

// drafting checks that the user can go on with the text in the prompt.
func (w *testWindow) drafting(text string) {
	w.t.Helper()
	if got, at := w.chat.prompt.Value(), w.ui.Focused(); got != text || at != "prompt::input" {
		w.t.Errorf("the prompt has %q and the focus is on %q", got, at)
	}
}

func TestPickAModelOfTheProviderInUse(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, nil)
	w.agree("org/one", "org/one", "muxon works with org/one")
	w.fill("prompt::input", "my draft")
	w.openPicker()
	want := []string{"zorp/org/one", "zorp/org/two", "lan/org/one", "broken/org/bad", "ollama/tiny:1b", "keyless/org/locked"}
	if got := w.offered(); !slices.Equal(got, want) {
		t.Errorf("the list has %q, want %q", got, want)
	}
	asked := s.requests()
	slices.Sort(asked)
	if !slices.Equal(asked, []string{"api tags", "broken models", "lan models", "zorp models"}) {
		t.Errorf("opening the list sent %q, want nothing that may cost money", asked)
	}
	if text := w.text(); !strings.Contains(text, "Model: org/one") || !strings.Contains(text, "$1.00") {
		t.Errorf("a screen reader does not get the model in use or a price:\n%s", text)
	}
	w.chooseModel("zorp two")
	w.agree("org/two", "org/two", "muxon works with org/two")
	w.drafting("my draft")
	if got := w.chat.session.Connection(); got.ProviderID != "zorp" || got.Model != "org/two" || config.LastModel() != "org/two" {
		t.Errorf("the chat uses %s of %s, and new chats %s", got.Model, got.ProviderID, config.LastModel())
	}
	if asked := s.requests(); len(asked) > 0 || len(w.problems()) > 0 {
		t.Errorf("picking sent %q; errors %v", asked, w.problems())
	}
}

func TestPickAModelOfAnotherProvider(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, nil)
	release := s.hold(t)
	w.fill("prompt::input", "my draft")
	w.openPicker()
	s.requests()
	w.chooseModel("office")
	w.agree("Connecting to Office LAN", "Connecting to Office LAN", "muxon works with org/one")
	w.drafting("my draft")
	if got := w.chat.session.Connection().ProviderID; got != "zorp" || !w.widget("model").Disabled {
		t.Errorf("while connecting the chat uses %s, and the picker is disabled: %t", got, w.widget("model").Disabled)
	}
	release()
	w.wait("connection", func() bool { return w.chat.connecting == "" })
	w.wait("note", func() bool {
		return strings.Contains(w.text(), "Connected to Office LAN with org/one. This chat uses it from now on.")
	})
	w.agree("org/one", "org/one", "muxon works with org/one. Price: free")
	w.drafting("my draft")
	if got := w.chat.session.Connection(); got.ProviderID != "lan" || got.Model != "org/one" || config.LastProvider() != "lan" {
		t.Errorf("the chat uses %s of %s, and new chats %s", got.Model, got.ProviderID, config.LastProvider())
	}
	if asked := s.requests(); !slices.Equal(asked, []string{"lan chat/completions org/one"}) {
		t.Errorf("connecting sent %q, want one request with the picked model", asked)
	}

	w.openPicker()
	w.chooseModel("tiny")
	w.wait("the local model", func() bool { return w.chat.session.Connection().ProviderID == "ollama" })
	w.agree("tiny:1b", "tiny:1b", "muxon works with tiny:1b")
}

func TestPickAModelThatFails(t *testing.T) {
	w := openChat(t, serveAll(t), nil)
	w.fill("prompt::input", "my draft")
	w.openPicker()
	w.chooseModel("bad")
	w.wait("failure", func() bool { return strings.Contains(w.text(), "Could not connect to Broken") })
	text := w.text()
	for _, want := range []string{"wrong key", "This chat stays with org/one."} {
		if !strings.Contains(text, want) {
			t.Errorf("the chat does not show %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "key-of-broken") {
		t.Errorf("the chat shows the key:\n%s", text)
	}
	w.agree("org/one", "org/one", "muxon works with org/one")
	w.drafting("my draft")
	if w.widget("model").Disabled || config.LastProvider() != "zorp" || config.LastModel() != "org/one" {
		t.Errorf("the picker is disabled: %t; new chats use %s of %s", w.widget("model").Disabled, config.LastModel(), config.LastProvider())
	}
}

func TestPickWhileAGoalRuns(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, endless{scripted.New(nil)})
	w.submit("think forever")
	w.wait("goal", func() bool { return w.chat.chat.Status().Running })
	w.openPicker()
	if hint := w.widget("model-hint").Text; !strings.Contains(hint, "can't ask Zorp for its models") {
		t.Errorf("for a provider that can't list its models the picker says %q", hint)
	}
	if got := w.offered(); got[0] != "zorp/org/one" {
		t.Errorf("the list has %q, want the models that muxon knows", got)
	}
	w.chooseModel("office")
	w.wait("connection", func() bool { return w.chat.session.Connection().ProviderID == "lan" })
	w.wait("note", func() bool { return strings.Contains(w.text(), "The running goal keeps its model.") })
	w.agree("org/one · then org/one of Office LAN", "org/one", "The next goal uses org/one of Office LAN. The running goal keeps org/one.")
	w.click("prompt::stop")
	w.wait("end", func() bool { return !w.chat.prompt.Busy() })
	w.agree("org/one", "org/one", "muxon works with org/one. Price: free")
}

func TestPickerWithoutAReadyProvider(t *testing.T) {
	useHome(t, `{"providers":{"zorp":{"base_url":"http://localhost:1/v1","title":"Zorp"}}}`)
	t.Setenv("OLLAMA_HOST", "http://127.0.0.1:1")
	w := open(t, Options{Version: "test"})
	w.show(newSession(t, nil))
	w.agree("Choose a model", "No model is connected", "No model is connected")
	w.openPicker()
	if hint := w.widget("model-hint").Text; !strings.HasPrefix(hint, "No provider is ready yet") {
		t.Errorf("it says %q", hint)
	}
	w.click("model-providers")
	w.ready()
	if !w.settings.open.Get() || w.chat.picker.open {
		t.Errorf("the settings are open: %t; the picker is open: %t", w.settings.open.Get(), w.chat.picker.open)
	}
}

func TestPickerAndSettingsAgree(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, nil)
	w.click("settings-open")
	w.ready()
	w.pick("settings-model", "two")
	w.ready()
	w.click("settings-close")
	w.agree("org/two", "org/two", "muxon works with org/two")
	w.openPicker()
	if option := w.chat.picker.options["zorp/org/two"]; !option.InUse {
		t.Errorf("the picker does not mark the model that the settings chose: %+v", w.chat.picker.options)
	}

	release := s.hold(t)
	w.chooseModel("office")
	w.click("settings-open")
	w.ready()
	w.settings.turnTo(page{provider: "lan"})
	w.layout()
	if w.click("settings-connect"); !strings.Contains(w.said(), "still connecting to Office LAN") {
		t.Errorf("connecting twice: the settings say %q", w.said())
	}
	release()
	w.wait("connection", func() bool { return w.chat.session.Connection().ProviderID == "lan" })
	w.ready()
	if text := w.widget("settings-model-used").Text; !strings.HasPrefix(text, "muxon works with org/one. Price: free") {
		t.Errorf("the open settings page says %q", text)
	}
	for i, p := range w.settings.found.Providers {
		if got := strings.HasSuffix(w.settings.describeProvider(i), "In use"); got != (p.ID == "lan") {
			t.Errorf("the settings show %q", w.settings.describeProvider(i))
		}
	}
}

func TestPickerWithManyModels(t *testing.T) {
	s := serveAll(t)
	for i := range 2000 {
		s.models["zorp"] = append(s.models["zorp"], fmt.Sprintf("vendor-%d/model-%04d", i%7, i))
	}
	w := openChat(t, s, nil)
	w.openPicker()
	if got := len(w.offered()); got < 2000 {
		t.Fatalf("the list has %d models", got)
	}
	w.chooseModel("1234 vendor")
	w.agree("vendor-2/model-1234", "vendor-2/model-1234", "muxon works with vendor-2/model-1234")
}

func TestPickerKeepsTheSearchWhileItLoads(t *testing.T) {
	w := openChat(t, serveAll(t), nil)
	w.click("model")
	w.fill("model-list::input", "org")
	w.ui.KeyDown(fluidui.KeyDown, false)
	at := w.widget("model-list").Command.Selected
	w.wait("models", func() bool { return len(w.models.offers) == 2 })
	if list := w.widget("model-list").Command; list.Query != "org" || at == "" || list.Selected != at {
		t.Errorf("after the models came the search is %q at %q, want org at %q", list.Query, list.Selected, at)
	}
	w.ui.KeyDown(fluidui.KeyEscape, false)
	w.layout()
	if w.chat.picker.open {
		t.Error("the picker is still open after Escape")
	}
	w.drafting("")
}

// providerRows are the rows of the providers beside the models, as a screen reader says them.
func (w *testWindow) providerRows() []string {
	w.t.Helper()
	list, rows := w.chat.picker.providers, []string{}
	for i := range list.Count() {
		rows = append(rows, w.chat.picker.describeProvider(i))
	}
	return rows
}

// clickProvider clicks a row of the providers with the mouse.
func (w *testWindow) clickProvider(row int) {
	w.t.Helper()
	b := w.chat.picker.providers.RowBounds(row)
	w.ui.PointerDown(b.X+b.W/2, b.Y+b.H/2)
	w.ui.PointerUp(b.X+b.W/2, b.Y+b.H/2)
	w.layout()
}

func TestFilterTheModelsByProvider(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, nil)
	w.openPicker()
	if at := w.ui.Focused(); at != "model-list::input" {
		t.Errorf("the focus is on %q, want the search", at)
	}
	want := []string{"Models of all providers", "Only models of Zorp", "Only models of Office LAN", "Only models of Broken", "Only models of Ollama"}
	if got := w.providerRows(); !slices.Equal(got[:len(want)], want) || !slices.Contains(got, "Only models of Keyless, which needs a key") {
		t.Fatalf("the providers are %q, want %q", got, want)
	}
	all := w.offered()
	s.requests()

	for _, tt := range []struct {
		row  int
		want []string
		hint string
	}{
		{row: 2, want: []string{"lan/org/one"}, hint: "muxon checks a model of another provider"},
		{row: 3, want: []string{"broken/org/bad"}, hint: "Broken did not list its models"},
		{row: 4, want: []string{"ollama/tiny:1b"}, hint: "muxon checks a model of another provider"},
		{row: 1, want: []string{"zorp/org/one", "zorp/org/two"}, hint: "muxon checks a model of another provider"},
		{row: 0, want: all, hint: "muxon checks a model of another provider"},
	} {
		w.clickProvider(tt.row)
		if got := w.offered(); !slices.Equal(got, tt.want) {
			t.Errorf("row %d shows %q, want %q", tt.row, got, tt.want)
		}
		if hint := w.widget("model-hint").Text; !strings.Contains(hint, tt.hint) {
			t.Errorf("row %d has the hint %q, want %q", tt.row, hint, tt.hint)
		}
	}
	if asked := s.requests(); len(asked) > 0 {
		t.Errorf("filtering sent %q", asked)
	}

	w.ui.KeyDown(fluidui.KeyDown, false)
	w.ui.KeyDown(fluidui.KeyDown, false)
	w.ui.KeyDown(fluidui.KeyEnter, false)
	w.layout()
	if at := w.ui.Focused(); at != "model-list::input" {
		t.Errorf("after Enter the focus is on %q, want the search", at)
	}
	w.ui.TextInput("one")
	w.layout()
	if got := w.offered(); !slices.Equal(got, []string{"lan/org/one"}) {
		t.Errorf("the search in one provider finds %q", got)
	}
	w.ui.KeyDown(fluidui.KeyEnter, false)
	w.wait("connection", func() bool { return w.chat.session.Connection().ProviderID == "lan" })

	w.openPicker()
	if got := w.chat.picker.providers.Selected(); got != 0 || len(w.offered()) != len(all) {
		t.Errorf("opened again, row %d is chosen and the list has %q", got, w.offered())
	}
}

func TestFilterByAProviderThatGoesAway(t *testing.T) {
	w := openChat(t, serveAll(t), nil)
	w.openPicker()
	w.clickProvider(3)
	if err := app.RemoveProvider(t.Context(), "broken"); err != nil {
		t.Fatal(err)
	}
	done := false
	w.models.load(nil, func(_, err error) {
		if err != nil {
			t.Error(err)
		}
		w.models.offer()
		done = true
	})
	w.wait("the providers", func() bool { return done })
	if got := w.offered(); w.chat.picker.only != "" || w.chat.picker.providers.Selected() != 0 || got[0] != "zorp/org/one" {
		t.Errorf("without the provider the list has %q, filtered by %q", got, w.chat.picker.only)
	}
}

func TestPickAModelThatNeedsAKey(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, nil)
	w.openPicker()
	s.requests()
	w.chooseModel("locked")
	w.ready()
	if !w.settings.open.Get() || w.settings.at.provider != "keyless" || w.chat.picker.open {
		t.Fatalf("the settings are open: %t, at %q; the picker is open: %t", w.settings.open.Get(), w.settings.at.provider, w.chat.picker.open)
	}
	w.fill("settings-key", "key-of-keyless")
	w.click("settings-connect")
	w.wait("connection", func() bool { return w.chat.session.Connection().ProviderID == "keyless" })
	if got := w.chat.session.Connection().Model; got != "org/locked" {
		t.Errorf("the chat uses %q, want the picked model", got)
	}
}

func TestSortTheModels(t *testing.T) {
	s := serveAll(t)
	w := openChat(t, s, nil)
	w.openPicker()
	s.requests()
	usual := w.offered()
	order := func(keys ...fluidui.Key) {
		t.Helper()
		if err := w.ui.Focus("model-order"); err != nil {
			t.Fatal(err)
		}
		w.keys(append([]fluidui.Key{fluidui.KeyEnter}, keys...)...)
		w.layout()
		if at := w.ui.Focused(); !w.chat.picker.open || at != "model-list::input" {
			t.Fatalf("after sorting the picker is open: %t, and the focus is on %q", w.chat.picker.open, at)
		}
	}
	shows := func(what string, want ...string) {
		t.Helper()
		if got := w.offered(); !slices.Equal(got, want) {
			t.Errorf("%s: the list has %q, want %q", what, got, want)
		}
	}

	search := func(words string) {
		t.Helper()
		if err := w.ui.SetCommandQuery("model-list", words); err != nil {
			t.Fatal(err)
		}
		w.layout()
	}

	order(fluidui.KeyDown, fluidui.KeyEnter)
	shows("by name", "broken/org/bad", "zorp/org/one", "lan/org/one", "zorp/org/two", "ollama/tiny:1b", "keyless/org/locked")
	order(fluidui.KeyDown, fluidui.KeyEnter)
	shows("by cost", "lan/org/one", "ollama/tiny:1b", "zorp/org/one", "broken/org/bad", "zorp/org/two", "keyless/org/locked")
	list := w.widget("model-list").Command
	if state, err := w.ui.CommandState("model-list"); err != nil || list.Selected != state.VisibleIDs[0] {
		t.Errorf("the list is at %q, want its first model (%v)", list.Selected, err)
	}
	if text := w.text(); !strings.Contains(text, "org/one · Office LAN") || !strings.Contains(text, "org/one · Zorp") {
		t.Errorf("models with the same name can't be told apart:\n%s", text)
	}

	search("org")
	shows("by cost with a search", "lan/org/one", "zorp/org/one", "broken/org/bad", "zorp/org/two", "keyless/org/locked")
	search("org/two")
	shows("an exact name", "zorp/org/two")
	search("")
	w.clickProvider(1)
	shows("one provider", "zorp/org/one", "zorp/org/two")
	w.clickProvider(0)

	w.chat.picker.close()
	w.layout()
	w.openPicker()
	shows("opened again", "lan/org/one", "ollama/tiny:1b", "zorp/org/one", "broken/org/bad", "zorp/org/two", "keyless/org/locked")
	order(fluidui.KeyUp, fluidui.KeyUp, fluidui.KeyEnter)
	shows("usual", usual...)
	if asked := s.requests(); slices.ContainsFunc(asked, func(call string) bool { return strings.Contains(call, "chat/completions") }) {
		t.Errorf("sorting sent %q", asked)
	}
}
