package app

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// listServer has the lists of two providers and a public catalog, and counts what was asked.
func listServer(t *testing.T) (url string, asked func() []string) {
	t.Helper()
	var (
		mu    sync.Mutex
		paths []string
	)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		paths = append(paths, r.URL.Path)
		mu.Unlock()
		switch r.URL.Path {
		case "/zorp/models":
			fmt.Fprint(w, `{"data":[{"id":"org/one"},{"id":"org/two","pricing":{"prompt":"0.000001","completion":"0.000002"}},{"id":"org/msg","api":{"messages":{}}}]}`)
		case "/catalog":
			fmt.Fprintf(w, `{"zorp":{"api":"http://%[1]s/zorp","models":{"org/one":{"cost":{"input":5,"output":6}},"org/two":{"cost":{"input":7,"output":8}}}},
				"other":{"api":"http://%[1]s/keyless","models":{"org/locked":{"cost":{"input":3,"output":4}}}}}`, r.Host)
		case "/zorp/chat/completions":
			fmt.Fprint(w, `{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`)
		default:
			http.Error(w, "no "+r.Header.Get("Authorization"), http.StatusUnauthorized)
		}
	}))
	t.Cleanup(srv.Close)
	setupProviders(t, strings.ReplaceAll(`{"providers":{"zorp":{"base_url":"URL/zorp"},"keyless":{"base_url":"URL/keyless"},"broken":{"base_url":"URL/broken"}}}`, "URL", srv.URL))
	t.Setenv("MUXON_MODEL_CATALOG", srv.URL+"/catalog")
	storeKey(t, "zorp")
	storeKey(t, "broken")
	return srv.URL, func() []string {
		mu.Lock()
		defer mu.Unlock()
		got := paths
		paths = nil
		slices.Sort(got)
		return got
	}
}

func madeUpProviders(t *testing.T) []ProviderChoice {
	t.Helper()
	return []ProviderChoice{findProvider(t, "zorp"), findProvider(t, "keyless"), findProvider(t, "broken")}
}

func priceIn(t *testing.T, providerID, model string) string {
	t.Helper()
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	return ModelPrice(manifest.Models, providerID, model)
}

func TestRefreshModels(t *testing.T) {
	_, asked := listServer(t)
	failed := RefreshModels(t.Context(), madeUpProviders(t))
	if len(failed) != 1 || failed["broken"] == nil || strings.Contains(failed["broken"].Error(), "key-of-broken") {
		t.Errorf("failed = %v, want only broken and no key", failed)
	}
	if got := asked(); !slices.Equal(got, []string{"/broken/models", "/catalog", "/zorp/models"}) {
		t.Errorf("it asked for %q", got)
	}
	for ref, want := range map[string]string{
		"zorp org/one":       "$5.00 in / $6.00 out per 1M",
		"zorp org/two":       "$1.00 in / $2.00 out per 1M",
		"keyless org/locked": "$3.00 in / $4.00 out per 1M",
	} {
		id, model, _ := strings.Cut(ref, " ")
		if got := priceIn(t, id, model); got != want {
			t.Errorf("%s costs %q, want %q", ref, got, want)
		}
	}
	RefreshModels(t.Context(), madeUpProviders(t))
	if got := asked(); !slices.Equal(got, []string{"/broken/models"}) {
		t.Errorf("soon after that it asked for %q", got)
	}
	storeKey(t, "keyless")
	if failed := RefreshModels(t.Context(), madeUpProviders(t)); failed["keyless"] == nil {
		t.Error("with a key it did not ask the provider itself")
	}
	if priceIn(t, "keyless", "org/locked") == "" {
		t.Error("the public list is gone although the provider did not answer")
	}
}

func TestPublicListWhenTheKeyIsRefused(t *testing.T) {
	listServer(t)
	storeKey(t, "keyless")
	keyless := []ProviderChoice{findProvider(t, "keyless")}
	if failed := RefreshModels(t.Context(), keyless); failed["keyless"] == nil {
		t.Error("it does not say that the key is refused")
	}
	if got := priceIn(t, "keyless", "org/locked"); got != "$3.00 in / $4.00 out per 1M" {
		t.Errorf("org/locked costs %q", got)
	}
}

func TestRefreshModelsWithoutACatalog(t *testing.T) {
	_, asked := listServer(t)
	t.Setenv("MUXON_MODEL_CATALOG", config.NoModelCatalog)
	RefreshModels(t.Context(), madeUpProviders(t))
	if got := asked(); slices.Contains(got, "/catalog") {
		t.Errorf("it asked for %q although the catalog is off", got)
	}
	if got := priceIn(t, "zorp", "org/one"); got != "" {
		t.Errorf("org/one costs %q", got)
	}
}

func TestKnowModel(t *testing.T) {
	listServer(t)
	zorp := findProvider(t, "zorp")
	if err := config.SaveListing("zorp", config.Listing{Address: zorp.Def.BaseURL, Read: time.Now(), Models: []provider.ModelInfo{{ID: "org/one"}}}); err != nil {
		t.Fatal(err)
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, ref := range []string{"zorp/org/two", "nobody/org/two", "plain"} {
		if err := KnowModel(t.Context(), manifest, ref); err != nil {
			t.Errorf("KnowModel(%q): %v", ref, err)
		}
	}
	if md, err := manifest.ResolveModel("zorp/org/two"); err != nil || md.InputPerM != 1 {
		t.Errorf("zorp/org/two is %+v, %v", md, err)
	}
	if err := KnowModel(t.Context(), manifest, "broken/org/two"); err == nil {
		t.Error("it does not say that the provider can't be asked")
	}
	gone := &config.Manifest{Models: []config.ModelDef{{ID: "old", Provider: "zorp", Model: "org/old", Gone: true}}}
	if err := KnowModel(t.Context(), gone, "old"); err != nil {
		t.Errorf("a model that is not listed: %v, want to leave it to the provider", err)
	}
}

func TestModelWithAnotherAPI(t *testing.T) {
	listServer(t)
	conn, err := Connect(t.Context(), findProvider(t, "zorp"), "", ConnectOptions{Model: "org/one"})
	if err != nil {
		t.Fatal(err)
	}
	chat := fmt.Sprintf("%T", conn.Provider)
	if _, err := Connect(t.Context(), findProvider(t, "zorp"), "", ConnectOptions{Model: "org/msg"}); err == nil || !strings.Contains(err.Error(), "anthropic") {
		t.Errorf("connecting with org/msg = %v, want a refusal by its API", err)
	}
	if err := conn.SetModel("org/msg"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%T", conn.Provider); got == chat {
		t.Errorf("org/msg needs another API, but its client is %s too", got)
	}
	list, err := conn.ListModels(t.Context())
	if err != nil || len(list.Models) != 3 {
		t.Errorf("with that client it lists %+v, %v", list.Models, err)
	}
	if err := conn.SetModel("org/one"); err != nil {
		t.Fatal(err)
	}
	if got := fmt.Sprintf("%T", conn.Provider); got != chat {
		t.Errorf("back at org/one the client is %s, want %s", got, chat)
	}
}

func TestFindAndFilterOptions(t *testing.T) {
	t.Parallel()
	options := []ModelOption{
		{ProviderID: "zorp", Provider: "Zorp", Name: "org/one"}, {ProviderID: "lan", Provider: "Office", Name: "org/one"}, {ProviderID: "lan", Provider: "Office", Name: "two"},
	}
	for ref, want := range map[string]string{"lan/org/one": "lan/org/one", "TWO": "lan/two", "org/one": "", "zorp/two": ""} {
		got, ok := FindOption(options, ref)
		if ok != (want != "") || ok && got.Ref() != want {
			t.Errorf("FindOption(%q) = %q, %t, want %q", ref, got.Ref(), ok, want)
		}
	}
	if got := FilterOptions(options, "office one", UsualOrder); len(got) != 1 || got[0].Ref() != "lan/org/one" {
		t.Errorf("FilterOptions = %+v", got)
	}
}

func TestKnowModelOfOllama(t *testing.T) {
	setupProviders(t, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/tags" {
			fmt.Fprint(w, `{"models":[{"name":"tiny:1b"}]}`)
			return
		}
		fmt.Fprint(w, `{}`)
	}))
	t.Cleanup(srv.Close)
	t.Setenv("OLLAMA_HOST", srv.URL)
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := KnowModel(t.Context(), manifest, "ollama/tiny:1b"); err != nil {
		t.Fatal(err)
	}
	if md, err := manifest.ResolveModel("ollama/tiny:1b"); err != nil || md.Model != "tiny:1b" {
		t.Errorf("the model is %+v, %v", md, err)
	}
}

func TestListOfAnotherKey(t *testing.T) {
	_, asked := listServer(t)
	RefreshModels(t.Context(), madeUpProviders(t))
	asked()
	if err := config.StoreProviderKey("zorp", "another-key"); err != nil {
		t.Fatal(err)
	}
	if zorp := findProvider(t, "zorp"); !zorp.dropOldListing() || zorp.dropOldListing() {
		t.Error("the list of the old key is not dropped once")
	}
	RefreshModels(t.Context(), madeUpProviders(t))
	if got := asked(); !slices.Contains(got, "/zorp/models") {
		t.Errorf("with another key it asked only for %q", got)
	}
}

func TestListingModelsKeepsTheProfileInUse(t *testing.T) {
	listServer(t)
	conn, err := Connect(t.Context(), findProvider(t, "zorp"), "", ConnectOptions{Model: "org/one"})
	if err != nil {
		t.Fatal(err)
	}
	worker, err := conn.Manifest.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	can := &worker.Capabilities
	can.ContextWindow, can.WindowAssumed, can.ToolProtocol, can.ProtocolAssumed = 100000, false, "native", false
	can.PromptVariant, can.MaxOutput, can.ParallelToolCalls = "standard", 9000, true
	want := *can
	list, err := conn.ListModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err := conn.AddModels(list); err != nil {
		t.Fatal(err)
	}
	after, err := conn.Manifest.ResolveRole("worker")
	if err != nil || !reflect.DeepEqual(after.Capabilities, want) {
		t.Errorf("after listing, the model can %+v, %v, want %+v", after.Capabilities, err, want)
	}
}

func TestConnectWithASlowCatalog(t *testing.T) {
	url, _ := listServer(t)
	held := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		select {
		case <-held:
		case <-r.Context().Done():
		}
	}))
	t.Cleanup(slow.Close)
	t.Cleanup(func() { close(held) })
	t.Setenv("MUXON_MODEL_CATALOG", slow.URL+"/"+url)
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	first := make(chan struct{})
	go func() {
		defer close(first)
		_, _ = publicCatalog(ctx)
	}()
	for len(catalogTurn) > 0 {
		time.Sleep(time.Millisecond)
	}
	short, stop := context.WithTimeout(t.Context(), 50*time.Millisecond)
	defer stop()
	began := time.Now()
	if err := findProvider(t, "zorp").refreshModels(short, 0); err != nil {
		t.Error(err)
	}
	if took := time.Since(began); took > 5*time.Second {
		t.Errorf("it waited %s for the download of another one", took)
	}
	if got := priceIn(t, "zorp", "org/two"); got == "" {
		t.Error("the list of the provider itself is lost")
	}
	cancel()
	<-first
}
