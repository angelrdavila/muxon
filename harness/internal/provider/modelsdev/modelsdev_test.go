package modelsdev

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

const sample = `{
	"zorp":{"api":"https://api.zorp.test/v1/","models":{
		"org/one":{"tool_call":true,"modalities":{"input":["text","image"],"output":["text"]},
			"limit":{"context":400000,"input":300000},
			"cost":{"input":1.5,"output":6,"cache_read":0.1,"tiers":[{"tier":{"type":"context","size":200000},"input":3}]}},
		"org/old":{"status":"deprecated","cost":{"input":1,"output":1}},
		"org/plan":{"modalities":{"output":["text"]},"cost":{"input":0,"output":0}},
		"org/draw":{"modalities":{"output":["image"]}},
		"org/odd":{"cost":"a lot"}}},
	"nameless":{"models":{"m":{}}},
	"empty":{"models":{}}}`

func TestParse(t *testing.T) {
	t.Parallel()
	catalog, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	yes := true
	want := Catalog{
		"zorp": {Address: "https://api.zorp.test/v1", Models: []provider.ModelInfo{
			{ID: "org/draw", Kind: "image"},
			{ID: "org/one", Kind: provider.KindChat, Vision: true, Tools: &yes, Window: provider.Window{Usable: 300000}, Price: &provider.Price{Input: 1.5, Output: 6, CacheRead: 0.1, UpTo: 200000}},
			{ID: "org/plan", Kind: provider.KindChat},
		}},
		"nameless": {Models: []provider.ModelInfo{{ID: "m"}}},
	}
	if diff := cmp.Diff(want, catalog); diff != "" {
		t.Errorf("Parse (-want +got):\n%s", diff)
	}
	for _, broken := range []string{"", "[]", "{}", "<html>"} {
		if got, err := Parse([]byte(broken)); err == nil {
			t.Errorf("Parse(%q) = %v, want an error", broken, got)
		}
	}
}

func TestFind(t *testing.T) {
	t.Parallel()
	catalog, err := Parse([]byte(sample))
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name, id, address string
		want              bool
	}{
		{"by address", "mine", "https://api.zorp.test/v1", true},
		{"by id", "zorp", "", true},
		{"another path of the server", "zorp", "https://api.zorp.test/v2", true},
		{"the name of another server", "zorp", "http://localhost:8080/v1", false},
		{"no address in the catalog", "nameless", "https://nameless.test", true},
		{"unknown", "quux", "https://quux.test", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			if _, ok := catalog.Find(tt.id, tt.address); ok != tt.want {
				t.Errorf("Find(%q, %q) = %t, want %t", tt.id, tt.address, ok, tt.want)
			}
		})
	}
	zorp, _ := catalog.Find("zorp", "")
	if _, ok := zorp.Model("org/gone"); ok {
		t.Error("it has a model that the catalog does not list")
	}
}

func TestFetch(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, sample)
	}))
	defer srv.Close()
	if catalog, err := Fetch(t.Context(), srv.Client(), srv.URL+"/api.json"); err != nil || len(catalog) != 2 {
		t.Errorf("Fetch = %v, %v", catalog, err)
	}
	if _, err := Fetch(t.Context(), srv.Client(), srv.URL+"/none"); err == nil {
		t.Error("Fetch reports no error for a missing page")
	}
}
