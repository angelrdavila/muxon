package router

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

func TestResolveEscalated(t *testing.T) {
	manifest := func(change func(m *config.Manifest)) *config.Manifest {
		m := &config.Manifest{
			Providers: map[string]config.ProviderDef{
				"zorp":  {BaseURL: "https://zorp.example", EscalatedModel: "big"},
				"other": {BaseURL: "https://other.example"},
			},
			Models: []config.ModelDef{
				{ID: "small", Provider: "zorp", Model: "zorp/small"},
				{ID: "big", Provider: "zorp", Model: "zorp/big"},
				{ID: "far", Provider: "other", Model: "far"},
			},
			Roles: map[string]config.RoleDef{"worker": {ModelID: "small"}},
		}
		change(m)
		return m
	}
	setProvider := func(m *config.Manifest, change func(p *config.ProviderDef)) {
		p := m.Providers["zorp"]
		change(&p)
		m.Providers["zorp"] = p
	}
	tests := []struct {
		name    string
		change  func(m *config.Manifest)
		want    string
		wantErr string
	}{
		{"the provider's model", func(*config.Manifest) {}, "zorp/big", ""},
		{"the role wins", func(m *config.Manifest) { m.Roles["escalated"] = config.RoleDef{ModelID: "far"} }, "far", ""},
		{"none set", func(m *config.Manifest) { setProvider(m, func(p *config.ProviderDef) { p.EscalatedModel = "" }) }, "", "catalog.json"},
		{"unknown model", func(m *config.Manifest) { m.Roles["escalated"] = config.RoleDef{ModelID: "nope"} }, "", "nope"},
		{"already the worker", func(m *config.Manifest) { m.Roles["worker"] = config.RoleDef{ModelID: "big"} }, "", "already"},
		{"company server", func(m *config.Manifest) {
			setProvider(m, func(p *config.ProviderDef) { p.MuxonServer = true })
			m.Roles["escalated"] = config.RoleDef{ModelID: "far"}
		}, "", "muxon-server"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			m := manifest(tt.change)
			worker, err := ResolveWorker(m, "")
			if err != nil {
				t.Fatal(err)
			}
			got, err := ResolveEscalated(m, worker)
			if tt.wantErr != "" {
				if err == nil || !strings.Contains(err.Error(), tt.wantErr) {
					t.Errorf("error = %v, want one about %q", err, tt.wantErr)
				}
				return
			}
			if err != nil || got.Model.Model != tt.want || got.Role != "escalated" {
				t.Errorf("ResolveEscalated() = %+v, %v, want %s", got, err, tt.want)
			}
		})
	}
}

func TestShippedEscalatedModelsExist(t *testing.T) {
	m, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for name, p := range m.Providers {
		if p.EscalatedModel == "" {
			continue
		}
		if md, err := m.ResolveModel(p.EscalatedModel); err != nil || md.Provider != name {
			t.Errorf("%s: escalated model %q = %+v, %v", name, p.EscalatedModel, md, err)
		}
	}
}
