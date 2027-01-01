package router

import (
	"cmp"
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/llamacpp"
)

// runningListTimeout bounds the wait for a server that the user started.
const runningListTimeout = 5 * time.Second

// IsLocal reports whether a provider runs models on the user's own computer. It needs no
// key, and its models are only known once it was asked.
func IsLocal(id string, def config.ProviderDef) bool {
	return id == OllamaProvider || RunsFiles(def)
}

// RunsFiles reports whether muxon runs the models of a provider itself, from files that the
// user adds.
func RunsFiles(def config.ProviderDef) bool { return def.API == config.LlamaCppAPI }

// LocalDef returns the definition with which muxon connects to a local provider.
func LocalDef(id string, def config.ProviderDef) config.ProviderDef {
	if RunsFiles(def) {
		return def
	}
	def.API, def.BaseURL, def.MaxConc = "ollama_chat", OllamaURL(), 1
	return def
}

// ModelsOf returns the models of a local provider.
func ModelsOf(ctx context.Context, id string, def config.ProviderDef) ([]config.ModelDef, error) {
	if !RunsFiles(def) {
		return LocalModels(ctx)
	}
	var found []llamacpp.Model
	if def.BaseURL == "" {
		inventory, err := llamacpp.For(id).Inventory()
		if err != nil {
			return nil, err
		}
		found = inventory.Models
	} else {
		ctx, cancel := context.WithTimeout(ctx, runningListTimeout)
		defer cancel()
		var err error
		if found, err = llamacpp.Running(ctx, def.BaseURL); err != nil {
			return nil, fmt.Errorf("can't reach the server at %s; start it, or remove its address: %w", def.BaseURL, err)
		}
	}
	models := make([]config.ModelDef, 0, len(found))
	for _, m := range found {
		model := config.ModelDef{ID: id + "/" + m.Name, Provider: id, Model: m.Name, Free: true}
		model.Capabilities.ContextWindow = cmp.Or(m.Context, localWindow)
		if m.Tools {
			model.Capabilities.ToolProtocol = "native"
		}
		if m.Vision || def.BaseURL == "" {
			model.Capabilities.Vision = &m.Vision
		}
		config.ApplyDefaults(&model.Capabilities)
		models = append(models, model)
	}
	return models, nil
}

// InstallLocal adds a local provider and the models that m doesn't have yet.
func InstallLocal(m *config.Manifest, id string, def config.ProviderDef, models []config.ModelDef) {
	m.Providers[id] = LocalDef(id, def)
	for _, model := range models {
		if _, err := m.ResolveModel(model.ID); err != nil {
			m.Models = append(m.Models, model)
		}
	}
}

// InstallNamed adds the models of the local provider that modelID names, as in
// llamacpp/my-model, so that a run without a connection can use one. It does nothing for a
// model that m has already.
func InstallNamed(ctx context.Context, m *config.Manifest, modelID string) error {
	if _, err := m.ResolveModel(modelID); err == nil {
		return nil
	}
	id, _, _ := strings.Cut(modelID, "/")
	def, ok := m.Providers[id]
	if !ok && id != OllamaProvider || !IsLocal(id, def) {
		return nil
	}
	models, err := ModelsOf(ctx, id, def)
	if err != nil {
		return err
	}
	InstallLocal(m, id, def, models)
	return nil
}

// StartLocal starts the server of a local provider, if that is up to muxon.
func StartLocal(ctx context.Context, id string, def config.ProviderDef) error {
	if !RunsFiles(def) || def.BaseURL != "" {
		return nil
	}
	return llamacpp.For(id).Start(ctx)
}
