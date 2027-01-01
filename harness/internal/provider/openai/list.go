package openai

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// ModelInfo is one entry in a provider's model list.
type ModelInfo struct {
	ID string
	// Kind is what the provider says the model does, such as "chat" or "embedding".
	// It is empty when the provider does not say, or uses a word muxon does not know.
	Kind string
	// Vision is set when the provider says that the model sees pictures.
	Vision bool
	// Window is what the provider says about the context window.
	Window provider.Window
	// Position is the place of the model in the list of the provider.
	Position int
}

// maxListBytes bounds a model list. The ones of large gateways have about a megabyte.
const maxListBytes = 16 << 20

const kindChat = "chat"

// NonChat reports whether the provider says the model is something other than a chat model.
func (i ModelInfo) NonChat() bool {
	return i.Kind != "" && i.Kind != kindChat
}

// tagKinds maps DeepInfra's documented surface tags to a model kind.
// Tags such as "vision" describe a chat model and are not listed.
var tagKinds = map[string]string{
	"chat":      kindChat,
	"vlm":       kindChat,
	"embed":     "embedding",
	"image-gen": "image",
	"video-gen": "video",
	"tts":       "speech",
	"stt":       "transcription",
}

// typeKinds holds the values OpenCode documents for a model's type field.
var typeKinds = map[string]bool{
	kindChat:        true,
	"embedding":     true,
	"image":         true,
	"video":         true,
	"transcription": true,
	"speech":        true,
	"decision":      true,
}

type modelEntry struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Slug is the id in the list for a plan of OpenAI. Visibility is then "list" for the
	// models to offer.
	Slug       string `json:"slug"`
	Visibility string `json:"visibility"`
	Type       string `json:"type"`
	Metadata   struct {
		Tags          []string        `json:"tags"`
		ContextLength json.RawMessage `json:"context_length"`
	} `json:"metadata"`
	// The context window. The names differ, so [modelEntry.window] reads them.
	ContextLength       json.RawMessage `json:"context_length"`
	ContextWindow       json.RawMessage `json:"context_window"`
	MaxModelLen         json.RawMessage `json:"max_model_len"`
	LoadedContextLength json.RawMessage `json:"loaded_context_length"`
	MaxContextLength    json.RawMessage `json:"max_context_length"`
	TopProvider         json.RawMessage `json:"top_provider"`
	Limit               json.RawMessage `json:"limit"`
	Meta                json.RawMessage `json:"meta"`
	// What a model takes. The forms differ, so [modelEntry.vision] reads them.
	Capabilities       json.RawMessage `json:"capabilities"`
	Modalities         json.RawMessage `json:"modalities"`
	Architecture       json.RawMessage `json:"architecture"`
	InputModalities    json.RawMessage `json:"input_modalities"`
	SupportsImageInput json.RawMessage `json:"supports_image_input"`
}

// vision reports whether the entry says that the model sees pictures. There is no
// standard for this. A provider with a form that is not known here says nothing, and
// then the user can set it.
func (e modelEntry) vision() bool {
	if slices.Contains(e.Metadata.Tags, "vision") || says(e.SupportsImageInput) {
		return true
	}
	if says(member(e.Capabilities, "vision")) || says(member(member(e.Capabilities, "image_input"), "supported")) {
		return true
	}
	for _, list := range []json.RawMessage{
		e.Capabilities, e.InputModalities, member(e.Modalities, "input"), member(e.Architecture, "input_modalities"),
	} {
		var inputs []string
		if json.Unmarshal(list, &inputs) == nil && slices.ContainsFunc(inputs, isPicture) {
			return true
		}
	}
	return false
}

// window returns what the entry says about the context window. There is no standard for
// this either. An entry with several usable sizes gets the smallest, because a request
// must fit in all of them.
func (e modelEntry) window() provider.Window {
	return provider.Window{
		Usable: smallest(
			e.ContextLength, e.ContextWindow, e.MaxModelLen, e.LoadedContextLength,
			e.Metadata.ContextLength, member(e.TopProvider, "context_length"),
			member(e.Limit, "context"), member(e.Meta, "n_ctx"),
		),
		Max: smallest(e.MaxContextLength, member(e.Meta, "n_ctx_train")),
	}
}

// smallest returns the smallest of the values that are a positive number of tokens, or 0.
func smallest(values ...json.RawMessage) int {
	least := 0
	for _, raw := range values {
		var tokens int
		if json.Unmarshal(raw, &tokens) == nil && tokens > 0 && (least == 0 || tokens < least) {
			least = tokens
		}
	}
	return least
}

func isPicture(input string) bool {
	return input == "vision" || input == "image" || strings.HasPrefix(input, "image/")
}

func says(raw json.RawMessage) bool {
	var yes bool
	return json.Unmarshal(raw, &yes) == nil && yes
}

// member returns a value of a JSON object, or nil.
func member(raw json.RawMessage, name string) json.RawMessage {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil {
		return nil
	}
	return object[name]
}

// kind reads OpenCode's type field, then DeepInfra's surface tags.
func (e modelEntry) kind() string {
	if typeKinds[e.Type] {
		return e.Type
	}
	kind := ""
	for _, tag := range e.Metadata.Tags {
		if tagKinds[tag] == kindChat {
			return kindChat
		}
		if known, ok := tagKinds[tag]; ok {
			kind = known
		}
	}
	return kind
}

type modelListResponse struct {
	Data   []modelEntry `json:"data"`
	Models []modelEntry `json:"models"`
}

// ListModels returns the models, sorted by id, from the provider's OpenAI-compatible /models endpoint.
func (c *Client) ListModels(ctx context.Context) ([]ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	c.authorize(req)
	resp, err := c.HTTPClient.Do(req)
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxListBytes))
	if err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	if resp.StatusCode >= 400 {
		return nil, fmt.Errorf("list models: %s: %s", resp.Status, errorMessage(body))
	}
	var wire modelListResponse
	if err := json.Unmarshal(body, &wire); err != nil {
		return nil, fmt.Errorf("list models: %w", err)
	}
	entries := wire.Data
	if len(entries) == 0 {
		entries = wire.Models
	}
	seen := map[string]bool{}
	var models []ModelInfo
	for _, entry := range entries {
		id := cmp.Or(entry.ID, entry.Slug, entry.Name)
		if id == "" || seen[id] || entry.Slug != "" && entry.Visibility != "" && entry.Visibility != "list" {
			continue
		}
		seen[id] = true
		models = append(models, ModelInfo{ID: id, Kind: entry.kind(), Vision: entry.vision(), Window: entry.window(), Position: len(models)})
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("list models: empty")
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}

// SeesPictures implements [provider.VisionReporter] with the model list.
func (c *Client) SeesPictures(ctx context.Context, model string) (bool, error) {
	models, err := c.ListModels(ctx)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(models, func(m ModelInfo) bool { return m.ID == model && m.Vision }), nil
}

// ContextWindow implements [provider.WindowReporter] with the model list.
func (c *Client) ContextWindow(ctx context.Context, model string) (provider.Window, error) {
	models, err := c.ListModels(ctx)
	if err != nil {
		return provider.Window{}, err
	}
	for _, m := range models {
		if m.ID == model {
			return m.Window, nil
		}
	}
	return provider.Window{}, nil
}
