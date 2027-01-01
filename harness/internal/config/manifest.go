package config

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"gopkg.in/yaml.v3"

	"github.com/angelrdavila/muxon/harness/internal/assets"
)

// Manifest is the parsed models.yaml document.
type Manifest struct {
	Version   int                    `yaml:"version"`
	Providers map[string]ProviderDef `yaml:"providers"`
	Roles     map[string]RoleDef     `yaml:"roles"`
	Models    []ModelDef             `yaml:"models"`
}

// LlamaCppAPI is the [ProviderDef].API of a provider whose models muxon runs itself, from
// files, unless its address names a server that the user started.
const LlamaCppAPI = "llama_cpp"

const responsesAPI = "openai_responses"

// ProviderAPIs are the values of [ProviderDef].API, the default first.
var ProviderAPIs = []string{"openai_chat", responsesAPI, "anthropic_messages", "ollama_chat", LlamaCppAPI}

// ProviderDef names a provider endpoint and credential env var. API is one of
// [ProviderAPIs].
type ProviderDef struct {
	API       string `yaml:"api" json:"api"`
	BaseURL   string `yaml:"base_url" json:"base_url"`
	APIKeyEnv string `yaml:"api_key_env" json:"api_key_env"`
	MaxConc   int    `yaml:"max_concurrency" json:"max_concurrency"`
	// Title is the display name. The id is shown when it is empty.
	Title string `yaml:"title" json:"title,omitempty"`
	// Logo is the name of a logo that muxon ships, or the path of a picture. A relative path
	// starts at the folder of catalog.json.
	Logo string `yaml:"logo" json:"logo,omitempty"`
	// Order sorts provider lists, lowest first.
	Order int `yaml:"order" json:"order,omitempty"`
	// DefaultModel is the id of the model that a new connection starts with.
	DefaultModel string `yaml:"default_model" json:"default_model,omitempty"`
	// EscalatedModel is the id of the stronger model that takes over when the
	// worker is stuck, unless the escalated role names one.
	EscalatedModel string `yaml:"escalated_model" json:"escalated_model,omitempty"`
	// SessionHeader is an HTTP header in which the provider wants a session id.
	SessionHeader string `yaml:"session_header" json:"session_header,omitempty"`
	// ResponsesModels are the provider's names of models that speak the OpenAI
	// Responses API although API is openai_chat. A name may be a path.Match pattern.
	ResponsesModels []string `yaml:"responses_models" json:"responses_models,omitempty"`
	// ResponsesURL is the Responses endpoint when it is not BaseURL + "/responses".
	ResponsesURL string `yaml:"responses_url" json:"responses_url,omitempty"`
	// FreeNote says what limits the use of the free models that the provider lists.
	FreeNote string `yaml:"free_note" json:"free_note,omitempty"`
	// ModelPaths are the model files and folders of the user that a llama_cpp provider runs.
	ModelPaths []string `yaml:"model_paths" json:"model_paths,omitempty"`
	// MuxonServer marks a company's muxon-server.
	MuxonServer bool `yaml:"-" json:"muxon_server,omitempty"`
	// SignIn is set for a provider that the user can sign in to in the browser.
	SignIn *SignInDef `yaml:"sign_in" json:"sign_in,omitempty"`
	// PlanPays is set by [Manifest.SetPlan].
	PlanPays bool `yaml:"-" json:"-"`
}

// RoleDef binds a logical role to a manifest model id.
type RoleDef struct {
	ModelID string `yaml:"model_id"`
}

// ModelDef describes one model entry.
type ModelDef struct {
	ID              string  `yaml:"id" json:"id"`
	Provider        string  `yaml:"provider" json:"provider"`
	Model           string  `yaml:"model" json:"model"`
	InputPerM       float64 `yaml:"input_per_m" json:"input_per_m"`
	OutputPerM      float64 `yaml:"output_per_m" json:"output_per_m"`
	CachedInputPerM float64 `yaml:"cached_input_per_m" json:"cached_input_per_m"`
	CacheWritePerM  float64 `yaml:"cache_write_per_m" json:"cache_write_per_m"`
	ReasoningPerM   float64 `yaml:"reasoning_per_m" json:"reasoning_per_m"`
	Free            bool    `yaml:"free,omitempty" json:"free,omitempty"`
	// API is one of [ProviderAPIs] when the model needs another one than its provider, and
	// BaseURL the address for it. An empty BaseURL means that of the provider.
	API     string `yaml:"api" json:"api,omitempty"`
	BaseURL string `yaml:"base_url" json:"base_url,omitempty"`
	// Listed means that the model comes only from a list, so that nobody wrote a profile.
	Listed bool `yaml:"-" json:"-"`
	// Gone means that muxon ships the model, but its provider does not list it any longer.
	Gone bool `yaml:"-" json:"-"`
	// Hidden keeps the model out of the lists that the user picks from.
	Hidden bool `yaml:"hidden" json:"hidden,omitempty"`
	// PriceNote is what the user has to know about the price.
	PriceNote string `yaml:"-" json:"-"`
	// PlanPays is set by [Manifest.SetPlan].
	PlanPays     bool         `yaml:"-" json:"-"`
	Capabilities Capabilities `yaml:"capabilities" json:"capabilities"`
}

// Capabilities holds model capability profile fields.
type Capabilities struct {
	ContextWindow int `yaml:"context_window" json:"context_window"`
	// WindowAssumed means that no profile gives the ContextWindow of this model, so that
	// what its server says comes first.
	WindowAssumed bool   `yaml:"-" json:"-"`
	ToolProtocol  string `yaml:"tool_protocol" json:"tool_protocol"`
	// ProtocolAssumed means that no profile names the ToolProtocol, so that muxon lets the
	// model try native tools first. [ApplyDefaults] sets it.
	ProtocolAssumed   bool   `yaml:"-" json:"-"`
	EditFormat        string `yaml:"edit_format" json:"edit_format"`
	PromptVariant     string `yaml:"prompt_variant" json:"prompt_variant"`
	StructuredOut     string `yaml:"structured_output" json:"structured_output"`
	MaxOutput         int    `yaml:"max_output_tokens" json:"max_output_tokens"`
	ParallelToolCalls bool   `yaml:"parallel_tool_calls" json:"parallel_tool_calls"`
	// Vision says whether the model sees pictures. Nil means that nobody said so, and
	// then muxon asks the provider and sends no pictures unless that says yes.
	Vision *bool `yaml:"vision" json:"vision,omitempty"`
}

// LoadEmbeddedManifest parses the shipped models.yaml.
func LoadEmbeddedManifest() (*Manifest, error) {
	return ParseManifest(assets.ModelsYAML)
}

// ParseManifest parses YAML bytes into a Manifest with defaults applied.
func ParseManifest(data []byte) (*Manifest, error) {
	var m Manifest
	if err := yaml.Unmarshal(data, &m); err != nil {
		return nil, err
	}
	for i := range m.Models {
		ApplyDefaults(&m.Models[i].Capabilities)
	}
	return &m, nil
}

// ApplyDefaults fills conservative capability defaults (D6-related defaults).
func ApplyDefaults(c *Capabilities) {
	if c.ContextWindow == 0 {
		c.ContextWindow, c.WindowAssumed = 32768, true
	}
	if c.ToolProtocol == "" {
		c.ToolProtocol, c.ProtocolAssumed = "two_step", true
	}
	if c.EditFormat == "" {
		c.EditFormat = "search_replace"
	}
	if c.PromptVariant == "" {
		c.PromptVariant = "compact"
	}
}

// ResolveRole returns the model for a role name.
func (m *Manifest) ResolveRole(role string) (*ModelDef, error) {
	rd, ok := m.Roles[role]
	if !ok {
		return nil, fmt.Errorf("unknown role %q", role)
	}
	for i := range m.Models {
		if m.Models[i].ID == rd.ModelID {
			return &m.Models[i], nil
		}
	}
	return nil, fmt.Errorf("role %q references unknown model_id %q", role, rd.ModelID)
}

// ResolveModel returns a model entry by its id, or else by its provider and the name that
// the provider has for it, as in provider/model.
func (m *Manifest) ResolveModel(id string) (*ModelDef, error) {
	for i := range m.Models {
		if m.Models[i].ID == id {
			return &m.Models[i], nil
		}
	}
	for i := range m.Models {
		if md := &m.Models[i]; md.Provider != "" && md.Provider+"/"+md.Model == id {
			return md, nil
		}
	}
	return nil, fmt.Errorf("unknown model id %q", id)
}

// ProviderForModel returns the merged provider definition for a model.
func (m *Manifest) ProviderForModel(md *ModelDef) (ProviderDef, error) {
	p, ok := m.Providers[md.Provider]
	if !ok {
		return ProviderDef{}, fmt.Errorf("unknown provider %q", md.Provider)
	}
	return p, nil
}

// DefaultModelFor returns the model that a new connection to a provider starts
// with: its default model, else the worker, else the first one with a profile. It skips
// those that are gone.
func (m *Manifest) DefaultModelFor(providerID string) (ModelDef, bool) {
	if md, err := m.ResolveModel(m.Providers[providerID].DefaultModel); err == nil && md.Provider == providerID && !md.Gone {
		return *md, true
	}
	if md, err := m.ResolveRole("worker"); err == nil && md.Provider == providerID && !md.Gone {
		return *md, true
	}
	for _, md := range m.Models {
		if md.Provider == providerID && !md.Listed && !md.Gone {
			return md, true
		}
	}
	return ModelDef{}, false
}

// ProviderIDs returns the provider ids in display order.
func (m *Manifest) ProviderIDs() []string {
	return slices.SortedFunc(maps.Keys(m.Providers), func(a, b string) int {
		return cmp.Or(cmp.Compare(m.Providers[a].Order, m.Providers[b].Order), cmp.Compare(a, b))
	})
}
