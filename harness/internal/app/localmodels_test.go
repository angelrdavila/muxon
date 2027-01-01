package app

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

const files = "llamacpp"

func TestAddConnectAndRemoveLocalModels(t *testing.T) {
	setupProviders(t, "")
	testutil.LlamaServer(t, testutil.LlamaWorks)
	t.Cleanup(StopServers)
	hub := map[string][]byte{"ada/zorp/zorp-Q1.gguf": testutil.ModelFile(1, nil), "ada/zorp/zorp-Q2.gguf": append(testutil.ModelFile(1, nil), 0)}
	testutil.NewModelHub(t, hub)

	if c, err := FileProvider(); err != nil || c.ID != files || !c.Local || !c.Ready() {
		t.Fatalf("FileProvider = %+v, %v", c, err)
	}
	if _, err := ConnectProvider(t.Context(), files, "", ConnectOptions{}); !errors.Is(err, ErrNoModels) {
		t.Fatalf("without models: %v", err)
	}
	var told []string
	report := func(text string) { told = append(told, text) }
	_, err := AddModels(t.Context(), files, "ada/zorp", report)
	choices, ok := errors.AsType[*ModelChoices](err)
	if !ok || len(choices.Choices) != 2 {
		t.Fatalf("a page with two models: %v", err)
	}
	added, err := AddModels(t.Context(), files, choices.Choices[0].Source, report)
	if err != nil || added.Only() != "zorp-Q1" || added.String() != "Added zorp-Q1." {
		t.Fatalf("AddModels = %v, %v", added, err)
	}
	if len(told) == 0 || !strings.HasPrefix(told[len(told)-1], "Downloading zorp-Q1: ") || !strings.HasSuffix(told[len(told)-1], "(100%)") {
		t.Errorf("progress = %q", told)
	}
	folder := t.TempDir()
	if err := os.WriteFile(filepath.Join(folder, "mine.gguf"), testutil.ModelFile(1, nil), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AddModels(t.Context(), files, folder, report); err != nil {
		t.Fatal(err)
	}

	conn, err := ConnectProvider(t.Context(), files, "", ConnectOptions{Model: "mine"})
	if err != nil {
		t.Fatal(err)
	}
	answer, err := conn.Provider.Complete(t.Context(), provider.Request{ModelID: conn.Model, Messages: []provider.Message{{Role: "user", Content: "hi"}}})
	if err != nil || answer.Text != "mine" {
		t.Errorf("it answers %q, %v", answer.Text, err)
	}
	list, err := conn.ListModels(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if names := conn.ChatModels(list); !slices.Equal(names, []string{"zorp-Q1", "mine"}) && !slices.Equal(names, []string{"mine", "zorp-Q1"}) {
		t.Errorf("models = %q", names)
	}
	if err := conn.SetModel("zorp-Q1"); err != nil {
		t.Errorf("another model: %v", err)
	}
	if start := startConnection(t); start.Reconnect != files {
		t.Errorf("the next session starts with %+v", start)
	}

	p := info(t, files)
	if !p.Shipped || len(p.Added) != 2 || !p.Added[0].Downloaded || p.Added[1].Name != folder || !strings.Contains(p.Added[1].Text, "1 model, ") {
		t.Errorf("the settings have %+v", p.Added)
	}
	if said, err := RemoveModels(files, "zorp-Q1"); err != nil || !strings.HasPrefix(said, "Deleted zorp-Q1") {
		t.Errorf("remove a download: %q, %v", said, err)
	}
	if said, err := RemoveModels(files, folder); err != nil || !strings.Contains(said, "Nothing was deleted") {
		t.Errorf("remove a folder: %q, %v", said, err)
	}
	if p := info(t, files); len(p.Added) != 0 {
		t.Errorf("left: %+v", p.Added)
	}
}

func TestUseARunningServer(t *testing.T) {
	setupProviders(t, "")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/models") {
			_, _ = w.Write([]byte(`{"data":[{"id":"theirs"}]}`))
			return
		}
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"ok"},"finish_reason":"stop"}]}`))
	}))
	added, err := AddModels(t.Context(), files, srv.URL, func(string) {})
	if err != nil || added.Only() != "" || !strings.Contains(added.String(), srv.URL+"/v1") {
		t.Fatalf("AddModels = %v, %v", added, err)
	}
	conn, err := ConnectProvider(t.Context(), files, "", ConnectOptions{})
	if err != nil || conn.Model != "theirs" {
		t.Fatalf("ConnectProvider = %+v, %v", conn, err)
	}
	if entries, err := AddedTo(files); err != nil || len(entries) != 1 || !strings.Contains(entries[0].Text, "running server") {
		t.Errorf("AddedTo = %+v, %v", entries, err)
	}
	srv.Close()
	if _, err := ConnectProvider(t.Context(), files, "", ConnectOptions{}); err == nil || !strings.Contains(err.Error(), "can't reach the server at "+srv.URL) {
		t.Errorf("after the server ended: %v", err)
	}
}

func TestAddModelsOnlyWhereFilesRun(t *testing.T) {
	setupProviders(t, `{"providers":{"zorp":{"base_url":"https://zorp.example/v1","title":"Zorp"}}}`)
	for _, id := range []string{"zorp", "ollama", "gone"} {
		if _, err := AddModels(t.Context(), id, "/x.gguf", func(string) {}); err == nil {
			t.Errorf("%s takes model files", id)
		}
	}
	if err := config.SaveProvider("gpu", config.ProviderDef{API: config.LlamaCppAPI, Title: "GPU"}); err != nil {
		t.Fatal(err)
	}
	if p := info(t, "gpu"); p.Shipped || !p.Local || !p.RunsFiles() {
		t.Errorf("a provider of the user that runs files: %+v", p)
	}
}
