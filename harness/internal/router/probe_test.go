package router

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestProbeChatWritesAcceptedSettings(t *testing.T) {
	var asked []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct{ Model string }
		_ = json.NewDecoder(r.Body).Decode(&body)
		asked = append(asked, body.Model)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"choices":[{"message":{"content":"{}","tool_calls":[{"id":"1","type":"function","function":{"name":"ping","arguments":"{}"}}]},"finish_reason":"tool_calls"}]}`))
	}))
	defer srv.Close()
	sn, err := Probe(context.Background(), config.ModelDef{ID: "zorp-1", Provider: "zorp", Model: "org/probe-model"}, config.ProviderDef{BaseURL: srv.URL}, "")
	if err != nil {
		t.Fatal(err)
	}
	if sn.StructuredOutput != "json_schema" || sn.ToolProtocol != "native" {
		t.Fatalf("%+v", sn)
	}
	if !slices.Equal(asked, []string{"org/probe-model", "org/probe-model"}) {
		t.Errorf("asked for %q, want the name that the provider has for the model", asked)
	}
	t.Setenv("MUXON_HOME", t.TempDir())
	if err := WriteSnippet(sn); err != nil {
		t.Fatal(err)
	}
	cat, err := config.LoadCatalog()
	if err != nil || len(cat.Models) != 1 || cat.Models[0].Model != "org/probe-model" || cat.Models[0].Provider != "zorp" {
		t.Errorf("the catalog has %+v, %v", cat.Models, err)
	}
}
