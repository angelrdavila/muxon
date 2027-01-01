package eval

import (
	"errors"
	"fmt"
	"maps"
	"path/filepath"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

// ModelChoice names the provider and model an operator wants to evaluate. The
// prices are per million tokens and apply only to models without known prices.
type ModelChoice struct {
	Provider   string
	Model      string
	InputPerM  float64
	OutputPerM float64
}

func (c ModelChoice) priced() bool {
	return c.InputPerM > 0 && c.OutputPerM > 0
}

// ProviderNames lists the names ModelChoice.Provider accepts for m. A shorter
// name is accepted too when only one provider starts with it. Providers on this
// computer are left out, because their models have no price to limit a run by.
func ProviderNames(m *config.Manifest) []string {
	names := slices.Sorted(maps.Keys(m.Providers))
	return slices.DeleteFunc(names, func(id string) bool { return router.IsLocal(id, m.Providers[id]) })
}

// PricedModels returns the models of a named provider that have prices.
func PricedModels(m *config.Manifest, providerName string) ([]config.ModelDef, error) {
	id, err := manifestProvider(m, providerName)
	if err != nil {
		return nil, err
	}
	var models []config.ModelDef
	for i := range m.Models {
		if m.Models[i].Provider == id && router.RatesFromModel(&m.Models[i]).CanEnforce() {
			models = append(models, m.Models[i])
		}
	}
	return models, nil
}

// SelectModel resolves a choice to a priced model in m. The model may be a
// manifest id or the provider's own name for it. A model m doesn't list is
// added with conservative default capabilities when the choice has prices.
func SelectModel(m *config.Manifest, c ModelChoice) (*config.ModelDef, error) {
	providerID, err := manifestProvider(m, c.Provider)
	if err != nil {
		return nil, err
	}
	known, err := PricedModels(m, c.Provider)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(known))
	for _, model := range known {
		ids = append(ids, model.ID)
	}
	listed := strings.Join(ids, ", ")
	if c.Model == "" {
		return nil, fmt.Errorf("choose a %s model: %s", c.Provider, listed)
	}
	if (c.InputPerM != 0 || c.OutputPerM != 0) && !c.priced() {
		return nil, errors.New("input and output prices must both be above zero")
	}
	model := findModel(m, providerID, c.Model)
	switch {
	case model == nil && !c.priced():
		return nil, fmt.Errorf("unknown %s model %q: use one of %s, or give its input and output prices", c.Provider, c.Model, listed)
	case model == nil:
		return addModel(m, providerID, c)
	case router.RatesFromModel(model).CanEnforce():
		if c.priced() {
			return nil, fmt.Errorf("model %q already has prices", model.ID)
		}
	case !c.priced():
		return nil, fmt.Errorf("model %q has no prices: give its input and output prices", model.ID)
	default:
		model.InputPerM, model.OutputPerM = c.InputPerM, c.OutputPerM
	}
	return model, nil
}

func manifestProvider(m *config.Manifest, name string) (string, error) {
	if _, ok := m.Providers[name]; ok {
		return name, nil
	}
	var matches []string
	for _, id := range ProviderNames(m) {
		if name != "" && strings.HasPrefix(id, name) {
			matches = append(matches, id)
		}
	}
	if len(matches) == 1 {
		return matches[0], nil
	}
	return "", fmt.Errorf("unknown provider %q: use %s", name, strings.Join(ProviderNames(m), ", "))
}

func findModel(m *config.Manifest, providerID, name string) *config.ModelDef {
	for i := range m.Models {
		model := &m.Models[i]
		if model.Provider == providerID && (model.ID == name || model.Model == name) {
			return model
		}
	}
	return nil
}

func addModel(m *config.Manifest, providerID string, c ModelChoice) (*config.ModelDef, error) {
	if other, err := m.ResolveModel(c.Model); err == nil {
		return nil, fmt.Errorf("model id %q belongs to provider %s", c.Model, other.Provider)
	}
	model := config.ModelDef{
		ID: c.Model, Provider: providerID, Model: c.Model,
		InputPerM: c.InputPerM, OutputPerM: c.OutputPerM,
	}
	config.ApplyDefaults(&model.Capabilities)
	m.Models = append(m.Models, model)
	return &m.Models[len(m.Models)-1], nil
}

// ProviderChoice returns the ModelChoice.Provider name for a model of m.
func ProviderChoice(m *config.Manifest, modelID string) (string, error) {
	model, err := m.ResolveModel(modelID)
	if err != nil {
		return "", err
	}
	if _, ok := m.Providers[model.Provider]; !ok {
		return "", fmt.Errorf("model %q uses provider %s, which is missing from the model manifest", modelID, model.Provider)
	}
	return model.Provider, nil
}

// DefaultTaskGlob finds the task basket from the repository root or harness/.
func DefaultTaskGlob() string {
	return findGlob(filepath.Join("evals", "tasks", "*.json"))
}

func findGlob(pattern string) string {
	parent := filepath.Join("..", pattern)
	if matches, _ := filepath.Glob(pattern); len(matches) == 0 {
		if matches, _ := filepath.Glob(parent); len(matches) > 0 {
			return parent
		}
	}
	return pattern
}

// CountBroken returns how many trials failed because of the provider, the
// harness or the grader rather than the agent.
func CountBroken(rows []ResultRow) int {
	broken := 0
	for _, row := range rows {
		switch row.Outcome {
		case OutcomeProviderError, OutcomeRuntimeError, OutcomeGraderInvalid:
			broken++
		}
	}
	return broken
}

// FilterTasks keeps the tasks with the given ids, or every task when ids is empty.
func FilterTasks(tasks []PreparedTask, ids []string) ([]PreparedTask, error) {
	if len(ids) == 0 {
		return tasks, nil
	}
	wanted := map[string]bool{}
	for _, id := range ids {
		wanted[id] = true
	}
	var kept []PreparedTask
	for _, task := range tasks {
		if wanted[task.Task.ID] {
			kept = append(kept, task)
			delete(wanted, task.Task.ID)
		}
	}
	for _, id := range ids {
		if wanted[id] {
			return nil, fmt.Errorf("no task has id %q", id)
		}
	}
	return kept, nil
}
