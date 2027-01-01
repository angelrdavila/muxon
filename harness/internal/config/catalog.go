package config

import (
	"cmp"
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// Catalog is the user-level provider registry (catalog.json).
type Catalog struct {
	Providers map[string]ProviderDef `json:"providers"`
	Models    []ModelDef             `json:"models"`
	// Worker is the model id that replaces the shipped default worker.
	Worker string `json:"worker,omitempty"`
	// Escalated is the model id that takes over when the worker is stuck.
	Escalated string `json:"escalated,omitempty"`
}

// CatalogPath returns the catalog file path from user config or MUXON_HOME default.
func CatalogPath() (string, error) {
	home, err := MuxonHome()
	if err != nil {
		return "", err
	}
	path := filepath.Join(home, "catalog.json")
	uc, err := LoadUserConfig()
	if err == nil && uc.Providers.Catalog != "" {
		path = expandHome(uc.Providers.Catalog, home)
	}
	return path, nil
}

func expandHome(p, home string) string {
	if len(p) >= 2 && p[:2] == "~/" {
		return filepath.Join(home, p[2:])
	}
	return p
}

// LoadCatalog reads catalog.json when present.
func LoadCatalog() (Catalog, error) {
	catalogFile.RLock()
	defer catalogFile.RUnlock()
	return readCatalog()
}

func readCatalog() (Catalog, error) {
	path, err := CatalogPath()
	if err != nil {
		return Catalog{}, err
	}
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return Catalog{}, nil
		}
		return Catalog{}, err
	}
	var c Catalog
	if err := json.Unmarshal(b, &c); err != nil {
		return Catalog{}, fmt.Errorf("read %s: %w", path, err)
	}
	return c, nil
}

// LoadMergedManifest embeds models.yaml and merges catalog overrides.
func LoadMergedManifest() (*Manifest, error) {
	base, err := LoadEmbeddedManifest()
	if err != nil {
		return nil, err
	}
	cat, err := LoadCatalog()
	if err != nil {
		return nil, err
	}
	return Merge(base, cat), nil
}

// Merge is [MergeCatalog] with the models that providers listed before and with the plans
// that the user signed in to.
func Merge(base *Manifest, cat Catalog) *Manifest {
	merged := MergeCatalog(base, cat)
	merged.addListings(base, cat)
	merged.MarkPlans()
	return merged
}

// MergeCatalog overlays catalog providers and models onto base.
func MergeCatalog(base *Manifest, cat Catalog) *Manifest {
	out := *base
	out.Providers = map[string]ProviderDef{}
	for k, v := range base.Providers {
		out.Providers[k] = v
	}
	if out.Providers == nil {
		out.Providers = map[string]ProviderDef{}
	}
	out.Models = slices.Clone(base.Models)
	for id, p := range cat.Providers {
		existing := out.Providers[id]
		if p.BaseURL != "" {
			out.move(id, &existing, p.BaseURL)
		}
		if p.API != "" {
			existing.API = p.API
		}
		if p.APIKeyEnv != "" {
			existing.APIKeyEnv = p.APIKeyEnv
		}
		if p.MaxConc != 0 {
			existing.MaxConc = p.MaxConc
		}
		existing.Title = cmp.Or(p.Title, existing.Title)
		existing.Logo = cmp.Or(p.Logo, existing.Logo)
		existing.Order = cmp.Or(p.Order, existing.Order)
		existing.DefaultModel = cmp.Or(p.DefaultModel, existing.DefaultModel)
		existing.EscalatedModel = cmp.Or(p.EscalatedModel, existing.EscalatedModel)
		existing.SessionHeader = cmp.Or(p.SessionHeader, existing.SessionHeader)
		existing.ResponsesURL = cmp.Or(p.ResponsesURL, existing.ResponsesURL)
		existing.FreeNote = cmp.Or(p.FreeNote, existing.FreeNote)
		existing.ResponsesModels = slices.Concat(existing.ResponsesModels, p.ResponsesModels)
		existing.ModelPaths = slices.Concat(existing.ModelPaths, p.ModelPaths)
		existing.MuxonServer = existing.MuxonServer || p.MuxonServer
		existing.SignIn = cmp.Or(p.SignIn, existing.SignIn)
		out.Providers[id] = existing
	}
	for _, cm := range cat.Models {
		found := false
		for i := range out.Models {
			if out.Models[i].ID == cm.ID {
				out.Models[i] = mergeModel(out.Models[i], cm)
				found = true
				break
			}
		}
		if !found {
			ApplyDefaults(&cm.Capabilities)
			out.Models = append(out.Models, cm)
		}
	}
	out.Roles = maps.Clone(base.Roles)
	if out.Roles == nil {
		out.Roles = map[string]RoleDef{}
	}
	if _, err := out.ResolveModel(cat.Worker); err == nil {
		out.Roles["worker"] = RoleDef{ModelID: cat.Worker}
	}
	if cat.Escalated != "" {
		out.Roles["escalated"] = RoleDef{ModelID: cat.Escalated}
	}
	return &out
}

// move gives def, the provider with that id, another address. What muxon ships about the
// Responses API is then left out, because most servers speak only Chat Completions.
func (m *Manifest) move(id string, def *ProviderDef, address string) {
	old := def.BaseURL
	def.BaseURL = address
	if strings.TrimRight(address, "/") == strings.TrimRight(old, "/") {
		return
	}
	def.ResponsesURL, def.ResponsesModels = "", nil
	if def.API == responsesAPI {
		def.API = ProviderAPIs[0]
	}
	for i := range m.Models {
		if md := &m.Models[i]; md.Provider == id {
			md.API, md.BaseURL = "", ""
		}
	}
}

func mergeModel(base, over ModelDef) ModelDef {
	if over.Provider != "" {
		base.Provider = over.Provider
	}
	if over.Model != "" {
		base.Model = over.Model
	}
	if over.InputPerM != 0 {
		base.InputPerM = over.InputPerM
	}
	if over.OutputPerM != 0 {
		base.OutputPerM = over.OutputPerM
	}
	if over.CachedInputPerM != 0 {
		base.CachedInputPerM = over.CachedInputPerM
	}
	if over.CacheWritePerM != 0 {
		base.CacheWritePerM = over.CacheWritePerM
	}
	if over.ReasoningPerM != 0 {
		base.ReasoningPerM = over.ReasoningPerM
	}
	base.Free = base.Free || over.Free
	base.Hidden = base.Hidden || over.Hidden
	base.API = cmp.Or(over.API, base.API)
	base.BaseURL = cmp.Or(over.BaseURL, base.BaseURL)
	base.Capabilities = mergeCaps(base.Capabilities, over.Capabilities)
	ApplyDefaults(&base.Capabilities)
	return base
}

// RememberProvider records a provider id in the user catalog without storing a key.
func RememberProvider(id, baseURL, keyEnv string) error {
	if id == "" {
		return fmt.Errorf("provider id required")
	}
	return editCatalog(func(cat *Catalog) error {
		if cat.Providers == nil {
			cat.Providers = map[string]ProviderDef{}
		}
		cur := cat.Providers[id]
		if baseURL != "" {
			cur.BaseURL = baseURL
		}
		if keyEnv != "" {
			cur.APIKeyEnv = keyEnv
		}
		cat.Providers[id] = cur
		return nil
	})
}

func mergeCaps(base, over Capabilities) Capabilities {
	if over.ContextWindow != 0 {
		base.ContextWindow, base.WindowAssumed = over.ContextWindow, false
	}
	if over.ToolProtocol != "" {
		base.ToolProtocol, base.ProtocolAssumed = over.ToolProtocol, false
	}
	if over.EditFormat != "" {
		base.EditFormat = over.EditFormat
	}
	if over.PromptVariant != "" {
		base.PromptVariant = over.PromptVariant
	}
	if over.StructuredOut != "" {
		base.StructuredOut = over.StructuredOut
	}
	if over.MaxOutput != 0 {
		base.MaxOutput = over.MaxOutput
	}
	if over.Vision != nil {
		base.Vision = over.Vision
	}
	return base
}
