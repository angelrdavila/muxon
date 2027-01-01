package provider

import (
	"context"
	"encoding/json"
	"time"
)

// Provider calls a model backend.
type Provider interface {
	Complete(ctx context.Context, req Request) (Response, error)
	Stream(ctx context.Context, req Request) (Stream, error)
}

// VisionReporter is a [Provider] that can ask its server which models see pictures.
type VisionReporter interface {
	// SeesPictures reports whether the server says that a model sees pictures. It is
	// false too when the server doesn't say.
	SeesPictures(ctx context.Context, model string) (bool, error)
}

// WindowReporter is a [Provider] that can ask its server for the context window of a model.
type WindowReporter interface {
	// ContextWindow returns what the server says about the window of a model. The
	// [Window] is zero when the server says nothing.
	ContextWindow(ctx context.Context, model string) (Window, error)
}

// Window is what a server says about the context window of a model, in tokens. Zero means
// that it does not say.
type Window struct {
	// Usable is what one request can have.
	Usable int `json:"usable,omitempty"`
	// Max is the most that the model can have. The server may have loaded it with less.
	Max int `json:"max,omitempty"`
}

// ResponseFormatKind selects structured output mode.
type ResponseFormatKind string

const (
	FormatNone       ResponseFormatKind = "none"
	FormatJSONObject ResponseFormatKind = "json_object"
	FormatJSONSchema ResponseFormatKind = "json_schema"
)

// ResponseFormat is optional structured output for completions.
type ResponseFormat struct {
	Kind   ResponseFormatKind
	Schema map[string]interface{}
	Name   string
}

// Constrains reports whether the format limits what the model can reply.
func (f ResponseFormat) Constrains() bool {
	return f.Kind != "" && f.Kind != FormatNone
}

// Looser moves one step down the structured output ladder.
func (f ResponseFormat) Looser() ResponseFormat {
	if f.Kind == FormatJSONSchema {
		return ResponseFormat{Kind: FormatJSONObject}
	}
	return ResponseFormat{Kind: FormatNone}
}

// Request is a normalized completion request.
type Request struct {
	ModelID         string
	Messages        []Message
	Tools           []ToolDef
	MaxOutputTokens int
	ResponseFormat  ResponseFormat
	// OnDelta receives the reply while the model writes it, on the goroutine that
	// called Complete. Complete still returns the whole reply. A provider that can't
	// stream leaves it out.
	OnDelta      func(Delta)
	Call         CallIdentity
	CallRecorder CallRecorder
}

// Delta is a piece of a reply.
type Delta struct {
	Text      string
	Reasoning string
	// Tool is the name of a tool that the model starts to write a call for.
	Tool string
	// Reset drops all earlier pieces, because the call starts over.
	Reset bool
}

// CallIdentity identifies a logical model call and its evaluation context.
// CallID and CallRecord.Attempt together identify one HTTP attempt.
type CallIdentity struct {
	RequestID string
	// CellID names the eval cell. It is empty outside evals.
	CellID string
	Role   string
	CallID string
}

// CallOutcome is the terminal result of one HTTP attempt.
type CallOutcome string

// Terminal results of one HTTP attempt.
const (
	CallOutcomeSuccess CallOutcome = "success"
	CallOutcomeFailure CallOutcome = "failure"
)

// CallRecord is the terminal accounting record for one HTTP attempt.
type CallRecord struct {
	CallIdentity
	Attempt int
	API     string
	ModelID string
	// ServedModel is the model that a muxon-server chose, when it says so.
	ServedModel        string
	StatusCode         int
	Outcome            CallOutcome
	ProviderRequestID  string
	ProviderResponseID string
	FinishReason       string
	Error              string
	Usage              Usage
	StartedAt          time.Time
	EndedAt            time.Time
}

// CallRecorder persists terminal call records. Implementations synchronize
// concurrent calls according to the caller's provider concurrency policy.
type CallRecorder interface {
	RecordCall(CallRecord) error
}

// Message is a chat message.
type Message struct {
	Role       string
	Content    string
	ToolCalls  []ToolCall
	ToolCallID string
	Name       string
	// Images are pictures of a user message or of a tool result.
	Images []Image `json:",omitempty"`
	// Replay is the Replay of the [Response] that this message came from.
	Replay json.RawMessage
	// Goal marks the message of the user that started the present goal. It is for muxon
	// itself and is never sent.
	Goal bool `json:"-"`
}

// ToolDef describes a tool for native protocol.
type ToolDef struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// ToolCall is a model-emitted tool invocation.
type ToolCall struct {
	ID        string
	Name      string
	Arguments json.RawMessage
}

// Response is a normalized completion response.
type Response struct {
	Text string
	// Reasoning is the model's thinking, when the provider returns it. It is for
	// people to read. Replay has what the model gets back.
	Reasoning    string
	ToolCalls    []ToolCall
	FinishReason string
	Usage        Usage
	ResponseID   string
	// Replay is what the provider wants back with this reply in the next requests, such as
	// the reasoning that led to a tool call. See [SealReplay].
	Replay json.RawMessage
}

// UsageFields reports which normalized usage metrics were present on the wire.
type UsageFields struct {
	InputTokens      bool
	OutputTokens     bool
	CachedTokens     bool
	CacheWriteTokens bool
	ReasoningTokens  bool
	ProviderCostUSD  bool
}

// Usage is normalized token usage. Present reports whether a usage object was
// returned. Complete reports whether input and output token counts are known;
// optional metrics and provider cost have independent presence flags.
type Usage struct {
	InputTokens      int
	OutputTokens     int
	CachedTokens     int
	CacheWriteTokens int
	ReasoningTokens  int
	ProviderCostUSD  float64
	Present          bool
	Complete         bool
	Fields           UsageFields
}

// Stream delivers completion chunks. Close finalizes an unfinished recorded
// attempt and must be called by consumers.
type Stream interface {
	Next() (Response, error)
	Close() error
}

// APIErrorKind classifies provider errors.
type APIErrorKind string

const (
	APIErrorToolsRejected      APIErrorKind = "tools_rejected"
	APIErrorConstraintRejected APIErrorKind = "constraint_rejected"
	APIErrorContextLength      APIErrorKind = "context_length"
	// APIErrorRefused means that the server won't serve the request, however often it
	// is sent, and that the message tells the user why.
	APIErrorRefused APIErrorKind = "refused"
)

// APIError is a typed provider failure.
type APIError struct {
	Kind       APIErrorKind
	StatusCode int
	Message    string
	// RetryAfter is how long the provider asked to wait. Zero means it didn't say.
	RetryAfter time.Duration
}

func (e *APIError) Error() string {
	return e.Message
}
