package openai

import (
	"encoding/json"
	"math"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// perToken turns a price for one token into one for a million.
const perToken = 1e6

// apiNames has the names that models.yaml uses for the protocols of a list, the preferred
// one first.
var apiNames = []struct{ listed, name string }{
	{"responses", "openai_responses"},
	{"messages", "anthropic_messages"},
	{"chat-completions", "openai_chat"},
}

// price returns what the entry says about the price, or nil. There is no standard for this.
// It knows the forms of OpenCode, OpenRouter and DeepInfra. For another form the public
// catalog has to know the price.
func (e modelEntry) price() *provider.Price {
	for _, read := range []func() (provider.Price, bool){e.costPrice, e.tokenPrice, e.millionPrice} {
		if price, ok := read(); ok {
			return &price
		}
	}
	return nil
}

// costPrice reads cost.text, which has prices for a million tokens.
func (e modelEntry) costPrice() (provider.Price, bool) {
	text := member(e.Cost, "text")
	input, output := member(text, "input"), member(text, "output")
	price, ok := bothPrices(member(input, "price"), member(output, "price"), 1)
	cache := member(input, "cache")
	price.CacheRead, _ = provider.Amount(member(cache, "read"), 1)
	price.CacheWrite = cheapest(member(cache, "write"))
	for _, side := range []json.RawMessage{input, output} {
		for _, override := range items(member(side, "overrides")) {
			price.Limit(smallest(member(member(member(override, "when"), "context"), "gt")))
		}
	}
	return price, ok
}

// tokenPrice reads pricing.prompt and pricing.completion, which are for one token.
func (e modelEntry) tokenPrice() (provider.Price, bool) {
	price, ok := bothPrices(member(e.Pricing, "prompt"), member(e.Pricing, "completion"), perToken)
	price.CacheRead, _ = provider.Amount(member(e.Pricing, "input_cache_read"), perToken)
	price.CacheWrite, _ = provider.Amount(member(e.Pricing, "input_cache_write"), perToken)
	for _, override := range items(member(e.Pricing, "overrides")) {
		price.Limit(smallest(member(override, "min_prompt_tokens")))
	}
	return price, ok
}

// millionPrice reads metadata.pricing, which has prices for a million tokens.
func (e modelEntry) millionPrice() (provider.Price, bool) {
	pricing := e.Metadata.Pricing
	price, ok := bothPrices(member(pricing, "input_tokens"), member(pricing, "output_tokens"), 1)
	price.CacheRead, _ = provider.Amount(member(pricing, "cache_read_tokens"), 1)
	return price, ok
}

func bothPrices(input, output json.RawMessage, scale float64) (provider.Price, bool) {
	in, okIn := provider.Amount(input, scale)
	out, okOut := provider.Amount(output, scale)
	return provider.Price{Input: in, Output: out}, okIn && okOut
}

// cheapest reads a price, or an object with one for each time that a cache lasts. The
// shortest time is the cheapest one, and the one that muxon uses.
func cheapest(raw json.RawMessage) float64 {
	if price, ok := provider.Amount(raw, 1); ok {
		return price
	}
	var times map[string]json.RawMessage
	if json.Unmarshal(raw, &times) != nil {
		return 0
	}
	least := math.Inf(1)
	for _, value := range times {
		if price, ok := provider.Amount(value, 1); ok {
			least = min(least, price)
		}
	}
	if math.IsInf(least, 1) {
		return 0
	}
	return least
}

func items(raw json.RawMessage) []json.RawMessage {
	var list []json.RawMessage
	_ = json.Unmarshal(raw, &list)
	return list
}

// tools returns what the entry says about tool calls, or nil.
func (e modelEntry) tools() *bool {
	var supported bool
	if json.Unmarshal(member(member(e.Capabilities, "tools"), "supported"), &supported) == nil {
		return &supported
	}
	var parameters []string
	if json.Unmarshal(e.SupportedParameters, &parameters) == nil && len(parameters) > 0 {
		supported = slices.Contains(parameters, "tools")
		return &supported
	}
	return nil
}

// api returns the protocol to use for the model and its address: the one that the entry
// recommends, or else another one that muxon speaks.
func (e modelEntry) api() (name, baseURL string) {
	var listed map[string]struct {
		BaseURL string `json:"base_url"`
	}
	if json.Unmarshal(e.API, &listed) != nil {
		return "", ""
	}
	var recommended string
	_ = json.Unmarshal(e.RecommendedAPI, &recommended)
	for _, api := range apiNames {
		if entry, ok := listed[api.listed]; ok && (name == "" || api.listed == recommended) {
			name, baseURL = api.name, entry.BaseURL
		}
	}
	return name, baseURL
}
