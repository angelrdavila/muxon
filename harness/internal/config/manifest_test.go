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
		ContextWindow: 32768,
		WindowAssumed: true,
		ToolProtocol:  "two_step",
		EditFormat:    "search_replace",
		PromptVariant: "compact",
	}
	if diff := cmp.Diff(want, c); diff != "" {
		t.Fatalf("ApplyDefaults (-want +got):\n%s", diff)
	}
}
