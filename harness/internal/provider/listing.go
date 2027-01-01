package provider

import (
	"encoding/json"
	"math"
	"strconv"
	"strings"
)

// KindChat is the [ModelInfo].Kind of a model that muxon can work with.
const KindChat = "chat"

// ModelInfo is what a list of models says about one of them.
type ModelInfo struct {
	ID string `json:"id"`
	// Kind is what the model does, such as "chat" or "embedding". It is empty when the list
	// does not say, or uses a word muxon does not know.
	Kind string `json:"kind,omitempty"`
	// Vision is set when the list says that the model sees pictures.
	Vision bool `json:"vision,omitempty"`
	// Tools says whether the model calls tools. It is nil when the list does not say.
	Tools *bool `json:"tools,omitempty"`
	// Window is what the list says about the context window.
	Window Window `json:"window,omitzero"`
	// Price is nil when the list does not say what the model costs.
	Price *Price `json:"price,omitempty"`
	// API is the protocol that the list recommends for the model, by the names that
	// models.yaml uses, and BaseURL its address. Both are empty if the list names none that
	// muxon speaks.
	API     string `json:"api,omitempty"`
	BaseURL string `json:"base_url,omitempty"`
	// Position is the place of the model in the list.
	Position int `json:"position,omitempty"`
}

// NonChat reports whether the list says the model is something other than a chat model.
func (i ModelInfo) NonChat() bool { return i.Kind != "" && i.Kind != KindChat }

// Complete returns i with what other knows and i does not.
func (i ModelInfo) Complete(other ModelInfo) ModelInfo {
	if i.Kind == "" {
		i.Kind = other.Kind
	}
	if i.Tools == nil {
		i.Tools = other.Tools
	}
	if i.Price == nil {
		i.Price = other.Price
	}
	if i.Window == (Window{}) {
		i.Window = other.Window
	}
	i.Vision = i.Vision || other.Vision
	return i
}

// Price is what a model costs in USD per million tokens. A cache price of zero means that
// the list does not have it.
type Price struct {
	Input      float64 `json:"input"`
	Output     float64 `json:"output"`
	CacheRead  float64 `json:"cache_read,omitempty"`
	CacheWrite float64 `json:"cache_write,omitempty"`
	// UpTo is the size in tokens of the largest prompt with this price. Zero means that the
	// size makes no difference.
	UpTo int `json:"up_to,omitempty"`
}

// Free reports whether the model costs nothing.
func (p Price) Free() bool { return p.Input == 0 && p.Output == 0 }

// Limit makes tokens the largest prompt with the price, if that is less than before.
func (p *Price) Limit(tokens int) {
	if tokens > 0 && (p.UpTo == 0 || tokens < p.UpTo) {
		p.UpTo = tokens
	}
}

// Amount reads a price from a JSON number, or from a string with one, and multiplies it by
// scale. Some lists use a negative price for one that varies, so that is none.
func Amount(raw json.RawMessage, scale float64) (float64, bool) {
	text := strings.Trim(strings.TrimSpace(string(raw)), `"`)
	value, err := strconv.ParseFloat(text, 64)
	if err != nil || value < 0 || math.IsInf(value, 0) || math.IsNaN(value) {
		return 0, false
	}
	return math.Round(value*scale*1e9) / 1e9, true
}
