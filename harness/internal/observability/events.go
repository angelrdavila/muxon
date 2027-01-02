package observability

import (
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

const SchemaVersion = "1.0.0"

// Event is one JSONL trace record. Fields depend on Type.
type Event struct {
	Type string `json:"type"`

	SchemaVersion string `json:"schema_version,omitempty"`
	MuxonVersion  string `json:"muxon_version,omitempty"`
	Workspace     string `json:"workspace,omitempty"`

	Outcome string `json:"outcome,omitempty"`
	Reason  string `json:"reason,omitempty"`

	From string `json:"from,omitempty"`
	To   string `json:"to,omitempty"`

	Name          string `json:"name,omitempty"`
	OK            bool   `json:"ok,omitempty"`
	Salvaged      bool   `json:"salvaged,omitempty"`
	ApplyStrategy string `json:"apply_strategy,omitempty"`
	Round         int    `json:"round,omitempty"`

	// Arguments, Output and Detail hold workspace content. They are set only
	// when the session asked for tool details, and are redacted and clipped.
	Arguments string `json:"arguments,omitempty"`
	Output    string `json:"output,omitempty"`
	Detail    string `json:"detail,omitempty"`
	State     string `json:"state,omitempty"`

	Command    []string `json:"command,omitempty"`
	ExitCode   int      `json:"exit_code,omitempty"`
	Passed     bool     `json:"passed,omitempty"`
	DurationMS int64    `json:"duration_ms,omitempty"`

	TaskType         string  `json:"task_type,omitempty"`
	RouterConfidence float64 `json:"router_confidence,omitempty"`
	GoalID           string  `json:"goal_id,omitempty"`

	RequestID          string    `json:"request_id,omitempty"`
	CellID             string    `json:"cell_id,omitempty"`
	Role               string    `json:"role,omitempty"`
	CallID             string    `json:"call_id,omitempty"`
	Attempt            int       `json:"attempt,omitempty"`
	API                string    `json:"api,omitempty"`
	ModelID            string    `json:"model_id,omitempty"`
	ServedModel        string    `json:"served_model,omitempty"`
	StatusCode         int       `json:"status_code,omitempty"`
	ProviderRequestID  string    `json:"provider_request_id,omitempty"`
	ProviderResponseID string    `json:"provider_response_id,omitempty"`
	FinishReason       string    `json:"finish_reason,omitempty"`
	Error              string    `json:"error,omitempty"`
	StartedAt          time.Time `json:"started_at,omitzero"`
	EndedAt            time.Time `json:"ended_at,omitzero"`

	FromModel            string `json:"from_model,omitempty"`
	ToModel              string `json:"to_model,omitempty"`
	EscalationGeneration int    `json:"escalation_generation,omitempty"`

	TokensBefore int `json:"tokens_before,omitempty"`
	TokensAfter  int `json:"tokens_after,omitempty"`

	InputTokens      int     `json:"input_tokens,omitempty"`
	OutputTokens     int     `json:"output_tokens,omitempty"`
	CachedTokens     int     `json:"cached_tokens,omitempty"`
	CacheWriteTokens int     `json:"cache_write_tokens,omitempty"`
	ReasoningTokens  int     `json:"reasoning_tokens,omitempty"`
	CostUSD          float64 `json:"cost_usd,omitempty"`
	// CostKnown is set on a call when CostUSD is what it cost, also when that is zero.
	CostKnown bool `json:"cost_known,omitempty"`
	// ContextWindow is what the model of a call can take. It is set for the calls that
	// carry the conversation.
	ContextWindow int `json:"context_window,omitempty"`
	// ContextParts is what filled the context of a call that has a ContextWindow.
	ContextParts    ContextParts `json:"context_parts,omitzero"`
	ProviderCostUSD float64      `json:"provider_cost_usd,omitempty"`
	TotalCostUSD    float64      `json:"total_cost_usd,omitempty"`

	UsagePresent            bool    `json:"usage_present,omitempty"`
	UsageComplete           bool    `json:"usage_complete,omitempty"`
	InputTokensPresent      bool    `json:"input_tokens_present,omitempty"`
	OutputTokensPresent     bool    `json:"output_tokens_present,omitempty"`
	CachedTokensPresent     bool    `json:"cached_tokens_present,omitempty"`
	CacheWriteTokensPresent bool    `json:"cache_write_tokens_present,omitempty"`
	ReasoningTokensPresent  bool    `json:"reasoning_tokens_present,omitempty"`
	ProviderCostPresent     bool    `json:"provider_cost_usd_present,omitempty"`
	TotalProviderCostUSD    float64 `json:"total_provider_cost_usd,omitempty"`
	TotalEnforcementCostUSD float64 `json:"total_enforcement_cost_usd,omitempty"`
	CallCount               int     `json:"call_count,omitempty"`
	CompleteUsageCalls      int     `json:"complete_usage_calls,omitempty"`
	InputTokensCalls        int     `json:"input_tokens_calls,omitempty"`
	OutputTokensCalls       int     `json:"output_tokens_calls,omitempty"`
	CachedTokensCalls       int     `json:"cached_tokens_calls,omitempty"`
	CacheWriteTokensCalls   int     `json:"cache_write_tokens_calls,omitempty"`
	ReasoningTokensCalls    int     `json:"reasoning_tokens_calls,omitempty"`
	ProviderCostCalls       int     `json:"provider_cost_calls,omitempty"`
	ListCostCalls           int     `json:"list_cost_calls,omitempty"`
	EnforcementCostCalls    int     `json:"enforcement_cost_calls,omitempty"`

	ToolRounds         int `json:"tool_rounds,omitempty"`
	VerifyAttempts     int `json:"verify_attempts,omitempty"`
	MalformedToolCalls int `json:"malformed_tool_calls,omitempty"`
	LoopsDetected      int `json:"loops_detected,omitempty"`
}

// UsageTotals aggregates session usage for session.end. Metric call counts
// report coverage: a metric total is complete when its count equals CallCount.
type UsageTotals struct {
	InputTokens        int
	OutputTokens       int
	CachedTokens       int
	CacheWriteTokens   int
	ReasoningTokens    int
	CostUSD            float64
	ProviderCostUSD    float64
	EnforcementCostUSD float64

	CallCount             int
	CompleteUsageCalls    int
	InputTokensCalls      int
	OutputTokensCalls     int
	CachedTokensCalls     int
	CacheWriteTokensCalls int
	ReasoningTokensCalls  int
	ProviderCostCalls     int
	ListCostCalls         int
	EnforcementCostCalls  int
}

// Add merges one model call into totals without converting missing metrics to
// reported zeros. Nonzero legacy values retain their historical behavior.
func (t *UsageTotals) addUsage(u provider.Usage) {
	fields := u.Fields
	if !u.Present && !u.Complete && fields == (provider.UsageFields{}) {
		fields.InputTokens = u.InputTokens != 0
		fields.OutputTokens = u.OutputTokens != 0
		fields.CachedTokens = u.CachedTokens != 0
		fields.CacheWriteTokens = u.CacheWriteTokens != 0
		fields.ReasoningTokens = u.ReasoningTokens != 0
		fields.ProviderCostUSD = u.ProviderCostUSD != 0
	}
	t.CallCount++
	if u.Complete {
		t.CompleteUsageCalls++
	}
	if fields.InputTokens {
		t.InputTokensCalls++
	}
	if fields.OutputTokens {
		t.OutputTokensCalls++
	}
	if fields.CachedTokens {
		t.CachedTokensCalls++
	}
	if fields.CacheWriteTokens {
		t.CacheWriteTokensCalls++
	}
	if fields.ReasoningTokens {
		t.ReasoningTokensCalls++
	}
	if fields.ProviderCostUSD {
		t.ProviderCostCalls++
	}
	t.InputTokens += u.InputTokens
	t.OutputTokens += u.OutputTokens
	t.CachedTokens += u.CachedTokens
	t.CacheWriteTokens += u.CacheWriteTokens
	t.ReasoningTokens += u.ReasoningTokens
	t.ProviderCostUSD += u.ProviderCostUSD
}

// Add merges one response using list-price accounting.
func (t *UsageTotals) Add(u provider.Usage, costUSD float64) {
	t.addUsage(u)
	t.CostUSD += costUSD
}

// AddCost merges one call with explicit price and budget completeness.
func (t *UsageTotals) AddCost(u provider.Usage, listCost float64, listKnown bool, enforcementCost float64, enforcementKnown bool) {
	t.addUsage(u)
	t.CostUSD += listCost
	t.EnforcementCostUSD += enforcementCost
	if listKnown {
		t.ListCostCalls++
	}
	if enforcementKnown {
		t.EnforcementCostCalls++
	}
}

func SessionStartEvent(muxonVersion, workspace string) Event {
	return Event{
		Type:          "session.start",
		SchemaVersion: SchemaVersion,
		MuxonVersion:  muxonVersion,
		Workspace:     workspace,
	}
}

func GoalStartEvent(taskType string, confidence float64) Event {
	return Event{
		Type:             "goal.start",
		TaskType:         taskType,
		RouterConfidence: confidence,
		GoalID:           "1",
	}
}

func SessionEndEvent(outcome, reason string, totals UsageTotals, toolRounds, verifyAttempts, escalations, malformed, loops int) Event {
	return Event{
		Type:                    "session.end",
		Outcome:                 outcome,
		Reason:                  reason,
		TotalCostUSD:            totals.CostUSD,
		TotalProviderCostUSD:    totals.ProviderCostUSD,
		TotalEnforcementCostUSD: totals.EnforcementCostUSD,
		InputTokens:             totals.InputTokens,
		OutputTokens:            totals.OutputTokens,
		CachedTokens:            totals.CachedTokens,
		CacheWriteTokens:        totals.CacheWriteTokens,
		ReasoningTokens:         totals.ReasoningTokens,
		CallCount:               totals.CallCount,
		CompleteUsageCalls:      totals.CompleteUsageCalls,
		InputTokensCalls:        totals.InputTokensCalls,
		OutputTokensCalls:       totals.OutputTokensCalls,
		CachedTokensCalls:       totals.CachedTokensCalls,
		CacheWriteTokensCalls:   totals.CacheWriteTokensCalls,
		ReasoningTokensCalls:    totals.ReasoningTokensCalls,
		ProviderCostCalls:       totals.ProviderCostCalls,
		ListCostCalls:           totals.ListCostCalls,
		EnforcementCostCalls:    totals.EnforcementCostCalls,
		ToolRounds:              toolRounds,
		VerifyAttempts:          verifyAttempts,
		EscalationGeneration:    escalations,
		MalformedToolCalls:      malformed,
		LoopsDetected:           loops,
	}
}

func StateTransitionEvent(from, to, reason string) Event {
	return Event{
		Type:   "state.transition",
		From:   from,
		To:     to,
		Reason: reason,
	}
}

// ToolCallEvent records a tool call the model made in the given round.
func ToolCallEvent(name string, round int) Event {
	return Event{Type: "tool.call", Name: name, Round: round}
}

func TruncatedByServerEvent() Event {
	return Event{Type: "truncated_by_server"}
}

// ToolResultEvent records how the tool call that was issued last ended.
func ToolResultEvent(name string, round int, ok bool, applyStrategy string, durationMS int64) Event {
	return Event{Type: "tool.result", Name: name, Round: round, OK: ok, ApplyStrategy: applyStrategy, DurationMS: durationMS}
}

func VerifyRunEvent(cmd []string, exitCode int, passed bool, durationMS int64) Event {
	return Event{
		Type:       "verify.run",
		Command:    cmd,
		ExitCode:   exitCode,
		Passed:     passed,
		DurationMS: durationMS,
	}
}

// TestRecordEvent says whether the company's muxon-server stored a test record.
func TestRecordEvent(err error) Event {
	ev := Event{Type: "test.record", OK: err == nil}
	if err != nil {
		ev.Error = err.Error()
	}
	return ev
}

// SkillSkippedEvent records a skill that is not offered, and why.
func SkillSkippedEvent(problem error) Event {
	return Event{Type: "skill.skipped", Error: problem.Error()}
}

// SecretsSkippedEvent records secrets of the user that could not be read, so that commands can't
// get them and muxon can't hide their values, and why.
func SecretsSkippedEvent(problem error) Event {
	return Event{Type: "secrets.skipped", Error: problem.Error()}
}

// DesignSkippedEvent records why the design file that the settings name is not used.
func DesignSkippedEvent(problem error) Event {
	return Event{Type: "design.skipped", Error: problem.Error()}
}

// CallRecordEvent converts one terminal provider attempt into a trace event. Of an address
// in the error it keeps only the site, because a server can quote the conversation.
func CallRecordEvent(record provider.CallRecord) Event {
	return eventWithUsage(Event{
		Type:               "model.call",
		RequestID:          record.RequestID,
		CellID:             record.CellID,
		Role:               record.Role,
		CallID:             record.CallID,
		Attempt:            record.Attempt,
		API:                record.API,
		ModelID:            record.ModelID,
		ServedModel:        record.ServedModel,
		StatusCode:         record.StatusCode,
		Outcome:            string(record.Outcome),
		ProviderRequestID:  record.ProviderRequestID,
		ProviderResponseID: record.ProviderResponseID,
		FinishReason:       record.FinishReason,
		Error:              security.OnlySites(record.Error),
		StartedAt:          record.StartedAt,
		EndedAt:            record.EndedAt,
	}, record.Usage)
}

func eventWithUsage(ev Event, u provider.Usage) Event {
	ev.InputTokens = u.InputTokens
	ev.OutputTokens = u.OutputTokens
	ev.CachedTokens = u.CachedTokens
	ev.CacheWriteTokens = u.CacheWriteTokens
	ev.ReasoningTokens = u.ReasoningTokens
	ev.ProviderCostUSD = u.ProviderCostUSD
	ev.UsagePresent = u.Present
	ev.UsageComplete = u.Complete
	ev.InputTokensPresent = u.Fields.InputTokens
	ev.OutputTokensPresent = u.Fields.OutputTokens
	ev.CachedTokensPresent = u.Fields.CachedTokens
	ev.CacheWriteTokensPresent = u.Fields.CacheWriteTokens
	ev.ReasoningTokensPresent = u.Fields.ReasoningTokens
	ev.ProviderCostPresent = u.Fields.ProviderCostUSD
	return ev
}

func EscalateEvent(fromModel, toModel, reason string, generation int) Event {
	return Event{
		Type:                 "escalate",
		FromModel:            fromModel,
		ToModel:              toModel,
		Reason:               reason,
		EscalationGeneration: generation,
	}
}

// EscalateSkippedEvent records why the stronger model that the user asked for did
// not take over.
func EscalateSkippedEvent(reason string) Event {
	return Event{Type: "escalate.skipped", Reason: reason}
}

// VisionRefusedEvent records that the server of a model takes no pictures, so that the
// model gets none for the rest of the session.
func VisionRefusedEvent(model string) Event {
	return Event{Type: "vision.refused", ModelID: model}
}

// VisionOffEvent records that a goal came with pictures of the user, but that the model
// is not known to see any, so it gets none.
func VisionOffEvent(model string) Event {
	return Event{Type: "vision.off", ModelID: model}
}

// CompactEvent records that old messages were shortened, with the estimated
// size of the history before and after.
func CompactEvent(tokensBefore, tokensAfter int) Event {
	return Event{Type: "compact.run", TokensBefore: tokensBefore, TokensAfter: tokensAfter}
}
