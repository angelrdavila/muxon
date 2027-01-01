package config

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// withListing gives the test a home with a provider zorp, the models in its catalog.json and
// a kept list. It returns what muxon then knows about zorp, by the name of the model.
func withListing(t *testing.T, zorp, models string, listing Listing) map[string]ModelDef {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	catalog := `{"providers":{"zorp":` + zorp + `},"models":[` + models + `]}`
	if err := os.WriteFile(filepath.Join(home, "catalog.json"), []byte(catalog), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SaveListing("zorp", listing); err != nil {
		t.Fatal(err)
	}
	return modelsOf(t, "zorp")
}

func modelsOf(t *testing.T, providerID string) map[string]ModelDef {
	t.Helper()
	manifest, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]ModelDef{}
	for _, md := range manifest.Models {
		if md.Provider == providerID {
			found[md.Model] = md
		}
	}
	return found
}

const (
	zorpURL = "https://api.zorp.test/v1"
	zorpDef = `{"base_url":"` + zorpURL + `","free_note":"for a while"}`
)

func TestListedModels(t *testing.T) {
	yes, no := true, false
	found := withListing(t, zorpDef, `{"id":"mine","provider":"zorp","model":"org/mine","input_per_m":9,"output_per_m":9},
		{"id":"bare","provider":"zorp","model":"org/bare"}`, Listing{Address: zorpURL, Read: time.Now(), Models: []provider.ModelInfo{
		{ID: "org/new", Kind: "chat", Vision: true, Tools: &yes, Price: &provider.Price{Input: 1, Output: 2, CacheRead: 0.1, UpTo: 50000}, Window: provider.Window{Usable: 1000000}, API: "anthropic_messages", BaseURL: "https://api.zorp.test/msg"},
		{ID: "org/free", Price: &provider.Price{}, Tools: &no},
		{ID: "org/far", API: "openai_responses", BaseURL: "https://elsewhere.test/v1"},
		{ID: "org/mine", Price: &provider.Price{Input: 1, Output: 2}},
		{ID: "org/bare", Price: &provider.Price{Input: 3, Output: 4}},
		{ID: "org/draw", Kind: "image"},
	}})
	fresh := found["org/new"]
	if fresh.ID != "zorp/org/new" || !fresh.Listed || fresh.InputPerM != 1 || fresh.OutputPerM != 2 || fresh.CachedInputPerM != 0.1 {
		t.Errorf("a new model is %+v", fresh)
	}
	if can := fresh.Capabilities; can.ContextWindow != 50000 || can.ToolProtocol != "native" || can.Vision == nil || !*can.Vision {
		t.Errorf("a new model can %+v, want a window that ends where the price rises", can)
	}
	if fresh.API != "anthropic_messages" || fresh.BaseURL != "https://api.zorp.test/msg" {
		t.Errorf("a new model is reached with %q at %q", fresh.API, fresh.BaseURL)
	}
	if free := found["org/free"]; !free.Free || free.PriceNote != "for a while" || free.Capabilities.ToolProtocol != "two_step" {
		t.Errorf("a free model is %+v", free)
	}
	if far := found["org/far"]; far.ID == "" || far.API != "" || far.BaseURL != "" {
		t.Errorf("muxon would send the key to another server: %+v", far)
	}
	if mine := found["org/mine"]; mine.ID != "mine" || mine.InputPerM != 9 || mine.OutputPerM != 9 {
		t.Errorf("the price of the user is gone: %+v", mine)
	}
	if bare := found["org/bare"]; bare.ID != "bare" || bare.InputPerM != 3 {
		t.Errorf("a model without a price got none: %+v", bare)
	}
	if _, ok := found["org/draw"]; ok {
		t.Error("a model that draws is offered for chats")
	}
}

func TestListingOfAnotherAddress(t *testing.T) {
	found := withListing(t, zorpDef, "", Listing{Address: "https://old.zorp.test", Models: []provider.ModelInfo{{ID: "org/new"}}})
	if len(found) != 0 {
		t.Errorf("zorp has %v, want nothing from a list for another address", found)
	}
}

func TestListingKeepsTheAPIOfTheUser(t *testing.T) {
	found := withListing(t, `{"base_url":"`+zorpURL+`","api":"openai_chat"}`, "", Listing{Address: zorpURL, Models: []provider.ModelInfo{{ID: "org/new", API: "openai_responses", BaseURL: zorpURL}}})
	if got := found["org/new"]; got.ID == "" || got.API != "" {
		t.Errorf("the list replaces the API that the user set: %+v", got)
	}
}

func TestABrokenListingIsNotUsed(t *testing.T) {
	withListing(t, zorpDef, "", Listing{Address: zorpURL, Models: []provider.ModelInfo{{ID: "org/new"}}})
	path, err := modelFile("zorp")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if found := modelsOf(t, "zorp"); len(found) != 0 {
		t.Errorf("a broken list gives %v", found)
	}
}

func TestShippedModelsThatAreGone(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	base, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for _, public := range []bool{false, true} {
		for id, def := range base.Providers {
			if err := SaveListing(id, Listing{Address: def.BaseURL, Public: public, Models: []provider.ModelInfo{{ID: "org/only"}}}); err != nil {
				t.Fatal(err)
			}
		}
		manifest, err := LoadMergedManifest()
		if err != nil {
			t.Fatal(err)
		}
		for _, md := range manifest.Models {
			if want := !public && !md.Listed; md.Gone != want {
				t.Errorf("public %t: %s is gone: %t, want %t", public, md.ID, md.Gone, want)
			}
		}
	}
}

func TestOwnAddressDropsTheShippedResponsesAPI(t *testing.T) {
	base := &Manifest{Providers: map[string]ProviderDef{"zorp": {BaseURL: zorpURL, ResponsesURL: zorpURL + "/other", API: "openai_responses"}}}
	for address, want := range map[string]ProviderDef{
		zorpURL:              {ResponsesURL: zorpURL + "/other", API: "openai_responses"},
		"http://localhost:1": {API: "openai_chat"},
	} {
		merged := MergeCatalog(base, Catalog{Providers: map[string]ProviderDef{"zorp": {BaseURL: address}}})
		if got := merged.Providers["zorp"]; got.ResponsesURL != want.ResponsesURL || got.API != want.API {
			t.Errorf("with the address %s it speaks %s, and the Responses API is at %q, want %+v", address, got.API, got.ResponsesURL, want)
		}
	}
}

func TestResolveModelByProvider(t *testing.T) {
	m := &Manifest{Models: []ModelDef{{ID: "a", Provider: "zorp", Model: "org/one"}, {ID: "zorp/org/two", Provider: "zorp", Model: "org/two"}}}
	for ref, want := range map[string]string{"a": "a", "zorp/org/one": "a", "zorp/org/two": "zorp/org/two"} {
		if md, err := m.ResolveModel(ref); err != nil || md.ID != want {
			t.Errorf("ResolveModel(%q) = %v, %v, want %s", ref, md, err, want)
		}
	}
	if md, err := m.ResolveModel("org/one"); err == nil {
		t.Errorf("without a provider it finds %v", md)
	}
}
