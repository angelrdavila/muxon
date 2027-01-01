// Package modelsdev reads models.dev, a public catalog of the models of many providers and
// what they cost. muxon uses it for what a provider does not say itself. A request for it
// says nothing about the user.
package modelsdev

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// DefaultURL is the address of the catalog.
const DefaultURL = "https://models.dev/api.json"

// maxBytes bounds the catalog, which has about 8 MB.
const maxBytes = 128 << 20

// Catalog has the providers of the catalog by their id.
type Catalog map[string]Provider

// Provider is a provider of the catalog and its models, sorted by id.
type Provider struct {
	// Address is the base URL of its API, if the catalog has it.
	Address string               `json:"address,omitempty"`
	Models  []provider.ModelInfo `json:"models"`
}

// Find returns the provider with that address, or else the one with that id, unless the
// catalog has an address on another server for it.
func (c Catalog) Find(id, address string) (Provider, bool) {
	if address = strings.TrimRight(address, "/"); address != "" {
		for _, name := range slices.Sorted(maps.Keys(c)) {
			if c[name].Address == address {
				return c[name], true
			}
		}
	}
	found, ok := c[id]
	if !ok || found.Address != "" && address != "" && host(found.Address) != host(address) {
		return Provider{}, false
	}
	return found, true
}

func host(address string) string {
	parsed, err := url.Parse(address)
	if err != nil {
		return address
	}
	return strings.ToLower(parsed.Hostname())
}

// Model returns what the catalog says about a model of the provider.
func (p Provider) Model(id string) (provider.ModelInfo, bool) {
	at, ok := slices.BinarySearchFunc(p.Models, id, func(m provider.ModelInfo, id string) int { return strings.Compare(m.ID, id) })
	if !ok {
		return provider.ModelInfo{}, false
	}
	return p.Models[at], true
}

// Fetch downloads the catalog from url.
func Fetch(ctx context.Context, client *http.Client, url string) (Catalog, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "muxon")
	resp, err := client.Do(req)
	if err != nil {
		return nil, fmt.Errorf("read the model catalog: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("read the model catalog: %s", resp.Status)
	}
	data, err := io.ReadAll(io.LimitReader(resp.Body, maxBytes))
	if err != nil {
		return nil, fmt.Errorf("read the model catalog: %w", err)
	}
	return Parse(data)
}

type wireModel struct {
	ID         string `json:"id"`
	Type       string `json:"type"`
	Status     string `json:"status"`
	ToolCall   *bool  `json:"tool_call"`
	Modalities struct {
		Input  []string `json:"input"`
		Output []string `json:"output"`
	} `json:"modalities"`
	Limit struct {
		Context float64 `json:"context"`
		Input   float64 `json:"input"`
	} `json:"limit"`
	Cost struct {
		Input      json.RawMessage `json:"input"`
		Output     json.RawMessage `json:"output"`
		CacheRead  json.RawMessage `json:"cache_read"`
		CacheWrite json.RawMessage `json:"cache_write"`
		Tiers      []struct {
			Tier struct {
				Type string  `json:"type"`
				Size float64 `json:"size"`
			} `json:"tier"`
		} `json:"tiers"`
	} `json:"cost"`
}

// Parse reads the JSON of the catalog. It leaves out models that are deprecated, and entries
// that it can't read.
func Parse(data []byte) (Catalog, error) {
	var wire map[string]struct {
		API    string                     `json:"api"`
		Models map[string]json.RawMessage `json:"models"`
	}
	if err := json.Unmarshal(data, &wire); err != nil {
		return nil, fmt.Errorf("read the model catalog: %w", err)
	}
	catalog := Catalog{}
	for id, entry := range wire {
		found := Provider{Address: strings.TrimRight(entry.API, "/")}
		for _, name := range slices.Sorted(maps.Keys(entry.Models)) {
			var model wireModel
			if json.Unmarshal(entry.Models[name], &model) != nil || model.Status == "deprecated" {
				continue
			}
			model.ID = name
			found.Models = append(found.Models, model.info())
		}
		if len(found.Models) > 0 {
			catalog[id] = found
		}
	}
	if len(catalog) == 0 {
		return nil, errors.New("read the model catalog: it is empty")
	}
	return catalog, nil
}

func (m wireModel) info() provider.ModelInfo {
	info := provider.ModelInfo{ID: m.ID, Kind: m.kind(), Tools: m.ToolCall, Vision: slices.Contains(m.Modalities.Input, "image"), Price: m.price()}
	info.Window.Usable = int(m.Limit.Context)
	if input := int(m.Limit.Input); input > 0 && (info.Window.Usable == 0 || input < info.Window.Usable) {
		info.Window.Usable = input
	}
	return info
}

// kind is the type of the model, or else what it makes.
func (m wireModel) kind() string {
	switch {
	case m.Type != "":
		return m.Type
	case len(m.Modalities.Output) == 0:
		return ""
	case slices.Contains(m.Modalities.Output, "text"):
		return provider.KindChat
	default:
		return m.Modalities.Output[0]
	}
}

// price is nil for a model that costs nothing, because the catalog also uses zero for one
// that a plan pays.
func (m wireModel) price() *provider.Price {
	input, okIn := provider.Amount(m.Cost.Input, 1)
	output, okOut := provider.Amount(m.Cost.Output, 1)
	price := provider.Price{Input: input, Output: output}
	if !okIn || !okOut || price.Free() {
		return nil
	}
	price.CacheRead, _ = provider.Amount(m.Cost.CacheRead, 1)
	price.CacheWrite, _ = provider.Amount(m.Cost.CacheWrite, 1)
	for _, tier := range m.Cost.Tiers {
		if tier.Tier.Type == "context" {
			price.Limit(int(tier.Tier.Size))
		}
	}
	return &price
}
