package router

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// TestModelFilesOfAnyProvider uses a provider with a made-up name, because only the API
// decides.
func TestModelFilesOfAnyProvider(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	testutil.LlamaServer(t, testutil.LlamaWorks)
	t.Cleanup(llamacpp.StopAll)
	file := filepath.Join(t.TempDir(), "blip.gguf")
	if err := os.WriteFile(file, testutil.ModelFile(9000, map[string]string{"tokenizer.chat_template": "tools"}), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.SaveProvider("zorp", config.ProviderDef{API: config.LlamaCppAPI, ModelPaths: []string{file}}); err != nil {
		t.Fatal(err)
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	if err := InstallNamed(t.Context(), manifest, "zorp/blip"); err != nil {
		t.Fatal(err)
	}
	p, bind, err := NewProviderForRole(manifest, "worker", "zorp/blip")
	if err != nil {
		t.Fatal(err)
	}
	if can := bind.Model.Capabilities; !bind.Model.Free || can.ContextWindow != 9000 || can.ToolProtocol != "native" || can.Vision == nil || *can.Vision {
		t.Errorf("the model is %+v", bind.Model)
	}
	answer, err := p.Complete(t.Context(), provider.Request{ModelID: bind.Model.Model, Messages: []provider.Message{{Role: "user", Content: "hi"}}})
	if err != nil || answer.Text != "blip" {
		t.Errorf("it answers %q, %v", answer.Text, err)
	}
	if err := InstallNamed(t.Context(), manifest, "gone/blip"); err != nil {
		t.Errorf("a provider that is not there: %v", err)
	}
}

func TestModelsOfARunningServer(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"org/blip"}]}`))
	}))
	def := config.ProviderDef{API: config.LlamaCppAPI, BaseURL: srv.URL + "/v1"}
	models, err := ModelsOf(t.Context(), "zorp", def)
	if err != nil || len(models) != 1 {
		t.Fatalf("ModelsOf = %+v, %v", models, err)
	}
	if m := models[0]; m.ID != "zorp/org/blip" || m.Model != "org/blip" || m.Capabilities.ToolProtocol != "two_step" || m.Capabilities.ContextWindow != 32768 || m.Capabilities.Vision != nil {
		t.Errorf("a server that says nothing about its model gives %+v", m)
	}
	srv.Close()
	if _, err := ModelsOf(t.Context(), "zorp", def); err == nil {
		t.Error("a server that is gone still has models")
	}
}
