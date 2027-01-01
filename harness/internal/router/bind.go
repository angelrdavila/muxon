package router

import (
	"errors"
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// Binding is a resolved role with model and provider metadata.
type Binding struct {
	Role         string
	Model        *config.ModelDef
	Provider     config.ProviderDef
	ProviderName string
}

// ResolveRole binds a manifest role to model and provider.
func ResolveRole(m *config.Manifest, role string) (*Binding, error) {
	md, err := m.ResolveRole(role)
	if err != nil {
		return nil, err
	}
	pd, err := m.ProviderForModel(md)
	if err != nil {
		return nil, err
	}
	if pd.API == "" {
		pd.API = "openai_chat"
	}
	return &Binding{
		Role:         role,
		Model:        md,
		Provider:     pd,
		ProviderName: md.Provider,
	}, nil
}

// ResolveWorker returns the worker binding, optionally overriding model id.
func ResolveWorker(m *config.Manifest, modelIDOverride string) (*Binding, error) {
	if modelIDOverride != "" {
		md, err := m.ResolveModel(modelIDOverride)
		if err != nil {
			return nil, err
		}
		pd, err := m.ProviderForModel(md)
		if err != nil {
			return nil, err
		}
		if pd.API == "" {
			pd.API = "openai_chat"
		}
		return &Binding{
			Role:         "worker",
			Model:        md,
			Provider:     pd,
			ProviderName: md.Provider,
		}, nil
	}
	return ResolveRole(m, "worker")
}

// ResolveEscalated returns the stronger model that takes over from worker: the
// escalated role, else the one its provider names. The error tells the user why
// there is none.
func ResolveEscalated(m *config.Manifest, worker *Binding) (*Binding, error) {
	id := m.Roles["escalated"].ModelID
	if id == "" {
		id = worker.Provider.EscalatedModel
	}
	if id == "" {
		return nil, fmt.Errorf(`no stronger model is set for %s; set "escalated" to a model id in catalog.json`, worker.ProviderName)
	}
	b, err := ResolveWorker(m, id)
	if err != nil {
		return nil, fmt.Errorf("escalated model: %w", err)
	}
	b.Role = "escalated"
	if b.Model.Gone {
		return nil, fmt.Errorf(`%s does not offer %s any longer; set "escalated" to another model id in catalog.json`, b.ProviderName, b.Model.Model)
	}
	if worker.Provider.MuxonServer && b.ProviderName != worker.ProviderName {
		return nil, errors.New("the company's muxon-server chooses the model, so muxon does not switch to another provider")
	}
	if b.ProviderName == worker.ProviderName && b.Model.Model == worker.Model.Model {
		return nil, fmt.Errorf("%s is already the escalated model", worker.Model.Model)
	}
	return b, nil
}
