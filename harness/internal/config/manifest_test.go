package config

import (
	"testing"

	"github.com/google/go-cmp/cmp"
)

func TestLoadEmbeddedManifestWorkerRole(t *testing.T) {
	m, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	model, err := m.ResolveRole("worker")
	if err != nil {
		t.Fatal(err)
	}
	if model.ID != "qwen4-35b" || model.Model != "Qwen/Qwen4-35B-A3B" {
		t.Fatalf("worker = %q (%q), want a model DeepInfra serves", model.ID, model.Model)
	}
	if model.Capabilities.ToolProtocol != "native" {
		t.Fatalf("protocol: %q", model.Capabilities.ToolProtocol)
	}
}

func TestApplyDefaults(t *testing.T) {
	c := Capabilities{}
	ApplyDefaults(&c)
	want := Capabilities{
		ContextWindow:   32768,
		WindowAssumed:   true,
		ToolProtocol:    "two_step",
		ProtocolAssumed: true,
		EditFormat:      "search_replace",
		PromptVariant:   "compact",
	}
	if diff := cmp.Diff(want, c); diff != "" {
		t.Fatalf("ApplyDefaults (-want +got):\n%s", diff)
	}
}

func TestProtocolIsAssumedOnlyWithoutAProfile(t *testing.T) {
	base := &Manifest{Models: []ModelDef{{ID: "known"}, {ID: "open"}}}
	for i := range base.Models {
		ApplyDefaults(&base.Models[i].Capabilities)
	}
	merged := MergeCatalog(base, Catalog{Models: []ModelDef{
		{ID: "known", Capabilities: Capabilities{ToolProtocol: "two_step"}},
		{ID: "open", Capabilities: Capabilities{ContextWindow: 1000}},
		{ID: "added", Capabilities: Capabilities{ToolProtocol: "fenced"}},
		{ID: "bare"},
	}})
	want := map[string]bool{"known": false, "open": true, "added": false, "bare": true}
	for _, model := range merged.Models {
		if model.Capabilities.ProtocolAssumed != want[model.ID] {
			t.Errorf("%s: assumed = %t, want %t", model.ID, model.Capabilities.ProtocolAssumed, want[model.ID])
		}
	}
}
