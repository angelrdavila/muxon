package app

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// setupProviders gives the test its own settings and key store, with the given
// catalog.json.
func setupProviders(t *testing.T, catalog string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	t.Setenv("OPENCODE_API_KEY", "")
	config.SetSecretStore(config.NewMemoryKeyring())
	t.Cleanup(func() { config.SetSecretStore(nil) })
	if catalog == "" {
		return
	}
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
}

func remember(t *testing.T, providerID, model string) {
	t.Helper()
	if err := config.SaveLastProvider(providerID); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveLastModel(model); err != nil {
		t.Fatal(err)
	}
}

func storeKey(t *testing.T, providerID string) {
	t.Helper()
	if err := config.StoreProviderKey(providerID, "key-of-"+providerID); err != nil {
		t.Fatal(err)
	}
}

func startConnection(t *testing.T) Start {
	t.Helper()
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	start, err := StartConnection(manifest)
	if err != nil {
		t.Fatal(err)
	}
	return start
}

func serve(t *testing.T, status int, body string) string {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)
	return srv.URL
}

func findProvider(t *testing.T, id string) ProviderChoice {
	t.Helper()
	choice, ok := FindProvider(id)
	if !ok {
		t.Fatalf("provider %q is not offered", id)
	}
	return choice
}

func TestConnectedProviderKeepsParallelAcrossModelSwitch(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	luna, err := manifest.ResolveModel("opencode-go-luna")
	if err != nil {
		t.Fatal(err)
	}
	choice := ProviderChoice{ID: "opencode-go", Title: "OpenCode Go", Def: manifest.Providers["opencode-go"], Model: *luna}
	installChoice(manifest, choice)
	connected, err := manifest.ResolveModel(choice.Model.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !connected.Capabilities.ParallelToolCalls || connected.Capabilities.ToolProtocol != "native" {
		t.Fatalf("connected capabilities = %+v", connected.Capabilities)
	}
	installWorkerModel(manifest, choice.ID, choice.Model.Model)
	worker, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if worker.ID != choice.Model.ID || !worker.Capabilities.ParallelToolCalls {
		t.Fatalf("worker after connect = %+v", worker)
	}
	if sees := worker.Capabilities.Vision; sees == nil || !*sees {
		t.Error("the profile of the model does not say that it sees pictures")
	}
	installWorkerModel(manifest, choice.ID, "gpt-6-luna-next")
	switched, err := manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if switched.Model != "gpt-6-luna-next" || !switched.Capabilities.ParallelToolCalls {
		t.Fatalf("worker after /model = %+v", switched)
	}
	if !switched.Capabilities.WindowAssumed || connected.Capabilities.WindowAssumed {
		t.Error("only the model without a profile must take its context window from the server")
	}
	if switched.Capabilities.Vision != nil {
		t.Errorf("a model without a profile sees pictures: %t", *switched.Capabilities.Vision)
	}
}

// TestProtocolOfAnotherModel switches from a model with a profile to one without.
func TestProtocolOfAnotherModel(t *testing.T) {
	for protocol, assumed := range map[string]bool{"native": false, "two_step": true, "fenced": true} {
		manifest := &config.Manifest{
			Providers: map[string]config.ProviderDef{"zorp": {}},
			Models:    []config.ModelDef{{ID: "a", Provider: "zorp", Model: "a", Capabilities: config.Capabilities{ToolProtocol: protocol}}},
			Roles:     map[string]config.RoleDef{"worker": {ModelID: "a"}},
		}
		installWorkerModel(manifest, "zorp", "b")
		worker, err := manifest.ResolveRole("worker")
		if err != nil {
			t.Fatal(err)
		}
		if caps := worker.Capabilities; worker.Model != "b" || caps.ToolProtocol != protocol || caps.ProtocolAssumed != assumed {
			t.Errorf("after a %s model: %+v, want assumed = %t", protocol, worker, assumed)
		}
	}
}

func TestDefaultModelsAreInManifest(t *testing.T) {
	t.Parallel()
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range ProviderChoices() {
		if c.Local {
			continue
		}
		md, err := manifest.ResolveModel(c.Model.ID)
		if err != nil {
			t.Fatal(err)
		}
		if md.Provider != c.ID || md.Model != c.Model.Model || md.InputPerM == 0 {
			t.Errorf("%s default %q does not match priced manifest entry %+v", c.Title, c.Model.Model, md)
		}
	}
}

func TestConnectAsksAnUnknownProviderForItsModels(t *testing.T) {
	url := serve(t, http.StatusOK, `{"data":[{"id":"org/one"},{"id":"org/two"}]}`)
	setupProviders(t, fmt.Sprintf(`{"providers":{"zorp":{"base_url":%q}}}`, url))
	conn, err := Connect(context.Background(), findProvider(t, "zorp"), "key", ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if conn.Model != "org/one" || conn.ProviderID != "zorp" || !conn.ModelGuessed {
		t.Errorf("connected %q of %q, guessed %t, want a guess of org/one of zorp", conn.Model, conn.ProviderID, conn.ModelGuessed)
	}
	list, err := conn.ListModels(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if got := conn.ChatModels(list); !slices.Equal(got, []string{"org/one", "org/two"}) {
		t.Errorf("ChatModels() = %q", got)
	}
	if err := conn.SetModel("org/two"); err != nil {
		t.Fatal(err)
	}
	conn.Remember()

	again, err := Connect(context.Background(), findProvider(t, "zorp"), "key", ConnectOptions{})
	if err != nil {
		t.Fatal(err)
	}
	if again.Model != "org/two" || again.ModelGuessed {
		t.Errorf("reconnected with %q, guessed %t, want the model the user chose", again.Model, again.ModelGuessed)
	}
}

func TestConnectChecksTheKeyOfAnyProvider(t *testing.T) {
	for _, id := range []string{"anthropic", "zorp"} {
		t.Run(id, func(t *testing.T) {
			url := serve(t, http.StatusUnauthorized, `{"type":"error","error":{"type":"authentication_error","message":"invalid key"}}`)
			setupProviders(t, fmt.Sprintf(`{"providers":{%q:{"base_url":%q}}}`, id, url))
			conn, err := Connect(context.Background(), findProvider(t, id), "bad", ConnectOptions{})
			if err == nil || conn.Provider != nil {
				t.Fatalf("Connect() with a bad key = %+v, %v, want an error", conn, err)
			}
			if config.LastProvider() != "" {
				t.Error("a failed connection is remembered for the next session")
			}
		})
	}
}

func TestConnectNeedsAKey(t *testing.T) {
	setupProviders(t, "")
	if _, err := Connect(context.Background(), findProvider(t, "anthropic"), "", ConnectOptions{}); err == nil {
		t.Error("Connect() without a key = nil")
	}
}

// asked is a provider that takes every model but "org/gone", and the models that it was
// asked to use.
func asked(t *testing.T) (url string, models *[]string) {
	t.Helper()
	models = new([]string)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet {
			http.NotFound(w, r)
			return
		}
		var body struct{ Model string }
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Errorf("%s: %v", r.URL.Path, err)
		}
		*models = append(*models, body.Model)
		if body.Model == "org/gone" {
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":{"message":"no such model"}}`)
			return
		}
		fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
	}))
	t.Cleanup(srv.Close)
	return srv.URL, models
}

func TestConnectWithAModel(t *testing.T) {
	url, models := asked(t)
	setupProviders(t, fmt.Sprintf(`{"providers":{"zorp":{"base_url":%q}},"models":[{"id":"zorp-1","provider":"zorp","model":"org/one"}]}`, url))
	remember(t, "zorp", "org/last")
	conn, err := Connect(context.Background(), findProvider(t, "zorp"), "key", ConnectOptions{Model: "org/new"})
	if err != nil {
		t.Fatal(err)
	}
	if conn.Model != "org/new" || conn.ModelGuessed || !slices.Equal(*models, []string{"org/new"}) {
		t.Errorf("connected with %q, guessed %t, and asked for %q; want only the wanted model", conn.Model, conn.ModelGuessed, *models)
	}
	if worker, err := conn.Manifest.ResolveRole("worker"); err != nil || worker.Model != "org/new" || worker.Provider != "zorp" {
		t.Errorf("worker = %+v, %v", worker, err)
	}
	if got := config.LastModel(); got != "org/new" {
		t.Errorf("the next session starts with %q", got)
	}

	if _, err := Connect(context.Background(), findProvider(t, "zorp"), "key", ConnectOptions{Model: "org/gone"}); err == nil {
		t.Error("Connect() with a model that the provider does not have = nil")
	}
	if provider, model := config.LastProvider(), config.LastModel(); provider != "zorp" || model != "org/new" {
		t.Errorf("after a failure the next session starts with %q of %q", model, provider)
	}
}

func TestLocalModels(t *testing.T) {
	setupProviders(t, "")
	t.Setenv("OLLAMA_HOST", serve(t, http.StatusOK, `{"models":[{"name":"zorp:3b"},{"name":"zorp:8b"}]}`))
	local := findProvider(t, "ollama")
	names, err := local.LocalModels(context.Background())
	if err != nil || !slices.Equal(names, []string{"zorp:3b", "zorp:8b"}) {
		t.Errorf("LocalModels() = %q, %v", names, err)
	}
	conn, err := Connect(context.Background(), local, "", ConnectOptions{Model: "zorp:8b"})
	if err != nil || conn.Model != "zorp:8b" {
		t.Errorf("connected with %q, %v", conn.Model, err)
	}
	if _, err := Connect(context.Background(), local, "", ConnectOptions{Model: "gone:1b"}); err == nil || !strings.Contains(err.Error(), "gone:1b is not installed") {
		t.Errorf("with a model that is not installed: %v", err)
	}
	if got := config.LastModel(); got != "zorp:8b" {
		t.Errorf("after a failure the next session starts with %q", got)
	}
	if _, err := findProvider(t, "openai").LocalModels(context.Background()); err == nil {
		t.Error("LocalModels() of a provider in the cloud = nil")
	}
}

func TestMatchModelName(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		query string
		want  ModelMatch
	}{
		{"ORG/Zorp-1 ", ExactMatch},
		{"1 org", NameMatch},
		{"", NameMatch},
		{"office zorp", ProviderMatch},
		{"lan", ProviderMatch},
		{"zorp-2", NoMatch},
	} {
		if got := MatchModelName("org/zorp-1", "Office lan", tt.query); got != tt.want {
			t.Errorf("MatchModelName(%q) = %d, want %d", tt.query, got, tt.want)
		}
	}
	conn := Connection{ProviderID: "lan", Title: "Office"}
	names := []string{"a", "my-office", "b", "office"}
	if got := conn.FilterModels(names, "office"); !slices.Equal(got, []string{"office", "my-office", "a", "b"}) {
		t.Errorf("FilterModels() = %q, want the best matches first", got)
	}
}

func TestStartConnection(t *testing.T) {
	const zorp = `{"providers":{"zorp":{"base_url":"http://localhost:1/v1"}},"models":[{"id":"zorp-1","provider":"zorp","model":"org/one"}]%s}`
	defaultWorker := WorkerProvider(nil)
	tests := []struct {
		name         string
		worker       string
		lastProvider string
		lastModel    string
		keys         []string
		provider     string
		model        string
		connected    bool
		reconnect    string
		hint         bool
	}{
		{name: "first run without a key", provider: defaultWorker, hint: true},
		{name: "first run with a key", keys: []string{defaultWorker}, provider: defaultWorker, connected: true},
		{name: "same provider and saved model", lastProvider: defaultWorker, lastModel: "org/saved", keys: []string{defaultWorker}, provider: defaultWorker, model: "org/saved", connected: true},
		{name: "the last provider comes before the default", lastProvider: "zorp", keys: []string{defaultWorker, "zorp"}, provider: "zorp", reconnect: "zorp"},
		{name: "the last provider has no key", lastProvider: "zorp", keys: []string{defaultWorker}, provider: defaultWorker, connected: true},
		{name: "the last provider is gone", lastProvider: "gone", keys: []string{defaultWorker}, provider: defaultWorker, connected: true},
		{name: "a configured worker comes first", worker: "zorp-1", lastProvider: defaultWorker, keys: []string{defaultWorker, "zorp"}, provider: "zorp", model: "org/one", connected: true},
		{name: "a configured worker without a key", worker: "zorp-1", lastProvider: defaultWorker, keys: []string{defaultWorker}, provider: "zorp", reconnect: defaultWorker},
		{name: "local stays local", worker: "zorp-1", lastProvider: "ollama", keys: []string{defaultWorker, "zorp"}, provider: "ollama", reconnect: "ollama"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			worker := ""
			if tt.worker != "" {
				worker = fmt.Sprintf(`,"worker":%q`, tt.worker)
			}
			setupProviders(t, fmt.Sprintf(zorp, worker))
			remember(t, tt.lastProvider, tt.lastModel)
			for _, id := range tt.keys {
				storeKey(t, id)
			}
			got := startConnection(t)
			if got.ProviderID != tt.provider || (got.Provider != nil) != tt.connected || got.Reconnect != tt.reconnect || (got.Hint != "") != tt.hint {
				t.Errorf("StartConnection() = provider %q, connected %t, reconnect %q, hint %q", got.ProviderID, got.Provider != nil, got.Reconnect, got.Hint)
			}
			if tt.model != "" && got.Model != tt.model {
				t.Errorf("model = %q, want %q", got.Model, tt.model)
			}
		})
	}
}

func TestSetModelLeavesARunningGoalAlone(t *testing.T) {
	setupProviders(t, "")
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	conn := Connection{ProviderID: "zorp", Manifest: manifest, Model: "org/one"}
	before, models := manifest.Roles["worker"], len(manifest.Models)
	if err := conn.SetModel("org/two"); err != nil {
		t.Fatal(err)
	}
	if manifest.Roles["worker"] != before || len(manifest.Models) != models {
		t.Error("SetModel() changed the manifest that a running goal may read")
	}
	worker, err := conn.Manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if worker.Model != "org/two" || worker.Provider != "zorp" || worker.Capabilities.ToolProtocol == "" {
		t.Errorf("worker = %+v", worker)
	}
}

func TestChatModelsHidesOtherKinds(t *testing.T) {
	t.Parallel()
	conn := Connection{ProviderID: "zorp", Model: "chat-2", Manifest: &config.Manifest{Models: []config.ModelDef{{Provider: "zorp", Model: "chat-3", InputPerM: 1}}}}
	list := ModelList{Models: []provider.ModelInfo{{ID: "chat-1"}, {ID: "embed-1", Kind: "embedding"}, {ID: "chat-2", Kind: "chat"}, {ID: "chat-3"}}}
	if got := strings.Join(conn.ChatModels(list), " "); got != "chat-2 chat-3 chat-1" {
		t.Errorf("ChatModels() = %s, want the current, then the priced, then the rest", got)
	}
	if len(list.NonChat()) != 1 || list.UnknownKind() != 2 {
		t.Errorf("%d non-chat and %d of unknown kind, want 1 and 2", len(list.NonChat()), list.UnknownKind())
	}
}
