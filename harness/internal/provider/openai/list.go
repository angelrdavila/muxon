package openai

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
)

// ModelInfo is one entry in a provider's model list.
type ModelInfo struct {
	ID string
	// Kind is what the provider says the model does, such as "chat" or "embedding".
	// It is empty when the provider does not say, or uses a word muxon does not know.
	Kind string
}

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
	ID       string `json:"id"`
	Name     string `json:"name"`
	Type     string `json:"type"`
	Metadata struct {
		Tags []string `json:"tags"`
	} `json:"metadata"`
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
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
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
		id := entry.ID
		if id == "" {
			id = entry.Name
		}
		if id == "" || seen[id] {
			continue
		}
		seen[id] = true
		models = append(models, ModelInfo{ID: id, Kind: entry.kind()})
	}
	if len(models) == 0 {
		return nil, fmt.Errorf("list models: empty")
	}
	sort.Slice(models, func(i, j int) bool { return models[i].ID < models[j].ID })
	return models, nil
}
