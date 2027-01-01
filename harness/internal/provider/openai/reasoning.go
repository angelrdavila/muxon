package openai

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// reasoningFields are the names that servers of the chat completions API use for the
// thinking of a model. Some models need it back, in the field that it came in, to go on
// after a tool call.
type reasoningFields struct {
	ReasoningContent *string           `json:"reasoning_content,omitempty"`
	Reasoning        *string           `json:"reasoning,omitempty"`
	ReasoningDetails []json.RawMessage `json:"reasoning_details,omitempty"`
}

var reasoningNames = []string{"reasoning_content", "reasoning_details", "reasoning"}

func (f reasoningFields) empty() bool {
	return f.ReasoningContent == nil && f.Reasoning == nil && len(f.ReasoningDetails) == 0
}

// carried is what the next request sends back.
func (f reasoningFields) carried() json.RawMessage {
	if f.empty() {
		return nil
	}
	data, err := json.Marshal(f)
	if err != nil {
		return nil
	}
	return data
}

func (f *reasoningFields) fill(name string) {
	blank := ""
	switch {
	case !f.empty():
	case name == "reasoning_content":
		f.ReasoningContent = &blank
	case name == "reasoning":
		f.Reasoning = &blank
	}
}

func filled(text string) *string {
	if text == "" {
		return nil
	}
	return &text
}

// reasoningDetail is the part of an entry of reasoning_details that muxon has to
// understand to put a streamed one together.
type reasoningDetail struct {
	Type    string           `json:"type"`
	Index   *json.RawMessage `json:"index"`
	Text    *string          `json:"text"`
	Summary *string          `json:"summary"`
}

func (d reasoningDetail) continues(before reasoningDetail) bool {
	if d.Type != before.Type || d.Text == nil && d.Summary == nil && before.Text == nil && before.Summary == nil {
		return false
	}
	return d.Index == nil && before.Index == nil || d.Index != nil && before.Index != nil && string(*d.Index) == string(*before.Index)
}

// joinDetails adds streamed entries to the ones before them. Pieces of one entry become one
// again, because a server checks that it gets back the entries that the model wrote.
func joinDetails(details, pieces []json.RawMessage) []json.RawMessage {
	for _, piece := range pieces {
		n := len(details)
		if n == 0 {
			details = append(details, piece)
			continue
		}
		var before, next reasoningDetail
		if json.Unmarshal(details[n-1], &before) != nil || json.Unmarshal(piece, &next) != nil || !next.continues(before) {
			details = append(details, piece)
			continue
		}
		details[n-1] = joinDetail(details[n-1], piece)
	}
	return details
}

func joinDetail(before, piece json.RawMessage) json.RawMessage {
	var whole, more map[string]json.RawMessage
	if json.Unmarshal(before, &whole) != nil || json.Unmarshal(piece, &more) != nil {
		return before
	}
	for name, value := range more {
		switch {
		case string(value) == "null":
		case name == "text" || name == "summary":
			var start, rest looseText
			_ = json.Unmarshal(whole[name], &start)
			_ = json.Unmarshal(value, &rest)
			if text, err := json.Marshal(start + rest); err == nil {
				whole[name] = text
			}
		default:
			whole[name] = value
		}
	}
	joined, err := json.Marshal(whole)
	if err != nil {
		return before
	}
	return joined
}

// reasoningUse is how the earlier reasoning goes back to a model.
type reasoningUse struct {
	// leftOut means that the server refuses it.
	leftOut bool
	// fill is a field that the server wants in every reply of the model, also in those that
	// muxon has no reasoning of.
	fill string
}

// reasoningSupport remembers per model how the server takes earlier reasoning.
type reasoningSupport struct {
	mu   sync.Mutex
	uses map[string]reasoningUse
}

func (s *reasoningSupport) use(model string) reasoningUse {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.uses[model]
}

func (s *reasoningSupport) remember(model string, use reasoningUse) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.uses == nil {
		s.uses = map[string]reasoningUse{}
	}
	s.uses[model] = use
}

// reasoningTry sends one call with the earlier reasoning in the form that the server takes.
type reasoningTry struct {
	support *reasoningSupport
	model   string
	use     reasoningUse
	// carries and lacks say whether messages of the call have reasoning, and whether some
	// have none.
	carries, lacks bool
}

func (s *reasoningSupport) try(req provider.Request, origin provider.Origin) *reasoningTry {
	t := &reasoningTry{support: s, model: req.ModelID, use: s.use(req.ModelID)}
	for _, m := range req.Messages {
		if m.Role == "assistant" {
			has := len(provider.OpenReplay(m.Replay, origin)) > 0
			t.carries, t.lacks = t.carries || has, t.lacks || !has
		}
	}
	return t
}

// namedReasoning returns the field for reasoning that a refusal is about, or "".
func namedReasoning(err error) string {
	var apiErr *provider.APIError
	if !errors.As(err, &apiErr) || apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return ""
	}
	at := slices.IndexFunc(reasoningNames, func(name string) bool { return strings.Contains(apiErr.Message, name) })
	if at < 0 {
		return ""
	}
	return reasoningNames[at]
}

// adapt takes the next form if the server refused the present one, or may have. It reports
// whether there is one to try.
func (t *reasoningTry) adapt(err error) bool {
	var apiErr *provider.APIError
	if t.use.leftOut || !errors.As(err, &apiErr) || apiErr.Kind != "" || limitRefused(err) {
		return false
	}
	if apiErr.StatusCode != http.StatusBadRequest && apiErr.StatusCode != http.StatusUnprocessableEntity {
		return false
	}
	name := namedReasoning(err)
	switch {
	case name != "" && name != "reasoning_details" && t.lacks && t.use.fill == "":
		t.use.fill = name
	case t.carries || t.use.fill != "":
		t.use = reasoningUse{leftOut: true}
	default:
		return false
	}
	return true
}

// worked records that the call went through with the present form.
func (t *reasoningTry) worked() {
	if t.use != t.support.use(t.model) {
		t.support.remember(t.model, t.use)
	}
}

// of returns the fields for a message of the model.
func (t *reasoningTry) of(m provider.Message, origin provider.Origin) reasoningFields {
	var fields reasoningFields
	if m.Role != "assistant" || t.use.leftOut {
		return fields
	}
	if data := provider.OpenReplay(m.Replay, origin); len(data) > 0 && json.Unmarshal(data, &fields) != nil {
		fields = reasoningFields{}
	}
	fields.fill(t.use.fill)
	return fields
}
