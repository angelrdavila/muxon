package eval

import (
	"fmt"
	"time"
)

// Result schema and analysis protocol versions, and the roles a block can have.
const (
	ResultSchemaVersion = "2.0.0"
	AnalysisVersion     = "1.0.0"

	AnalysisRoleDevelopment  = "development"
	AnalysisRoleConfirmation = "confirmation"
)

// Outcome is the terminal operational state of one eval cell.
type Outcome string

// Terminal outcomes in the v2 contract.
const (
	OutcomeSolved        Outcome = "solved"
	OutcomeUnsolved      Outcome = "unsolved"
	OutcomeAgentLimit    Outcome = "agent_limit"
	OutcomeTimeout       Outcome = "timeout"
	OutcomeCancelled     Outcome = "cancelled"
	OutcomeProviderError Outcome = "provider_error"
	OutcomeRuntimeError  Outcome = "runtime_error"
	OutcomeGraderInvalid Outcome = "grader_invalid"
	OutcomeBudgetStopped Outcome = "budget_stopped"
	OutcomeNotRun        Outcome = "not_run"
)

// ControlKind declares the expected behavior of an eval control.
type ControlKind string

// Admission control kinds.
const (
	ControlChangeRequired ControlKind = "change_required"
	ControlAlreadyFixed   ControlKind = "already_fixed"
	ControlIntegrity      ControlKind = "integrity"
)

// ControlExpectation declares how admission controls must grade.
type ControlExpectation struct {
	Kind      ControlKind `json:"kind,omitempty"`
	Base      string      `json:"base,omitempty"`
	NoOp      string      `json:"no_op,omitempty"`
	Reference string      `json:"reference,omitempty"`
	Wrong     string      `json:"wrong,omitempty"`
}

// WithDefaults returns explicit admission expectations for a task.
func (c ControlExpectation) WithDefaults() ControlExpectation {
	if c.Kind == "" {
		c.Kind = ControlChangeRequired
	}
	if c.Base == "" {
		if c.Kind == ControlAlreadyFixed {
			c.Base = "pass"
		} else {
			c.Base = "fail"
		}
	}
	if c.NoOp == "" {
		if c.Kind == ControlAlreadyFixed {
			c.NoOp = "pass"
		} else {
			c.NoOp = "fail"
		}
	}
	if c.Reference == "" {
		c.Reference = "pass"
	}
	if c.Wrong == "" {
		c.Wrong = "fail"
	}
	return c
}

// ResultRow is one terminal eval cell in results.jsonl.
type ResultRow struct {
	SchemaVersion         string            `json:"schema_version,omitempty"`
	RunID                 string            `json:"run_id,omitempty"`
	BlockID               string            `json:"block_id,omitempty"`
	ArmID                 string            `json:"arm_id,omitempty"`
	CellID                string            `json:"cell_id,omitempty"`
	TaskID                string            `json:"task_id"`
	Trial                 int               `json:"trial"`
	Reward                int               `json:"reward"`
	Outcome               Outcome           `json:"outcome,omitempty"`
	Attempted             bool              `json:"attempted,omitempty"`
	ValidScored           bool              `json:"valid_scored,omitempty"`
	PatchValid            bool              `json:"patch_valid,omitempty"`
	ModelID               string            `json:"model_id"`
	Provider              string            `json:"provider,omitempty"`
	Repository            string            `json:"repository,omitempty"`
	Cluster               string            `json:"cluster,omitempty"`
	Stratum               string            `json:"stratum,omitempty"`
	HarnessSHA            string            `json:"harness_sha,omitempty"`
	ManifestHash          string            `json:"manifest_hash,omitempty"`
	InputTokens           int               `json:"input_tokens"`
	OutputTokens          int               `json:"output_tokens"`
	CachedTokens          int               `json:"cached_tokens"`
	UsageComplete         bool              `json:"usage_complete,omitempty"`
	CostUSD               float64           `json:"cost_usd"`
	ListCostUSD           *float64          `json:"list_cost_usd,omitempty"`
	InvoiceCostUSD        *float64          `json:"invoice_cost_usd,omitempty"`
	CostComplete          bool              `json:"cost_complete,omitempty"`
	ToolRounds            int               `json:"tool_rounds"`
	Escalations           int               `json:"escalations"`
	MalformedToolCalls    int               `json:"malformed_tool_calls"`
	SalvagedToolCalls     int               `json:"salvaged_tool_calls,omitempty"`
	PatchApplies          int               `json:"patch_applies,omitempty"`
	WellFormedPatches     int               `json:"well_formed_patches,omitempty"`
	LoopsDetected         int               `json:"loops_detected"`
	TimeoutHit            bool              `json:"timeout_hit,omitempty"`
	Reason                string            `json:"reason,omitempty"`
	GraderExitCode        *int              `json:"grader_exit_code,omitempty"`
	GraderError           string            `json:"grader_error,omitempty"`
	ArtifactDir           string            `json:"artifact_dir,omitempty"`
	ProtectedFilesChanged bool              `json:"protected_files_changed,omitempty"`
	Overrides             map[string]string `json:"overrides,omitempty"`
	WallS                 float64           `json:"wall_s"`
	RecordedAt            time.Time         `json:"recorded_at"`
}

// OutcomeInput contains the evidence used to classify a cell.
type OutcomeInput struct {
	Scheduled       bool
	Attempted       bool
	Cancelled       bool
	BudgetStopped   bool
	AgentTimeout    bool
	ProviderError   bool
	RuntimeError    bool
	DirectorState   string
	GraderAttempted bool
	GraderInvalid   bool
	GraderPassed    bool
}

// ClassifyOutcome applies the v2 outcome precedence contract.
func ClassifyOutcome(in OutcomeInput) (Outcome, bool) {
	if !in.Scheduled {
		return OutcomeNotRun, false
	}
	if in.Cancelled {
		return OutcomeCancelled, false
	}
	if in.BudgetStopped {
		return OutcomeBudgetStopped, false
	}
	if in.AgentTimeout {
		return OutcomeTimeout, false
	}
	if in.ProviderError {
		return OutcomeProviderError, false
	}
	if in.RuntimeError {
		return OutcomeRuntimeError, false
	}
	if in.DirectorState != "done" {
		return OutcomeAgentLimit, false
	}
	if in.GraderInvalid {
		return OutcomeGraderInvalid, false
	}
	if !in.GraderAttempted {
		return OutcomeRuntimeError, false
	}
	if in.GraderPassed {
		return OutcomeSolved, true
	}
	return OutcomeUnsolved, true
}

// MakeCellID returns the stable identity of one planned cell.
func MakeCellID(blockID, armID, taskID string, replicate int) string {
	return fmt.Sprintf("%s/%s/%s/%04d", blockID, armID, taskID, replicate)
}

// ApplyOutcome sets the reward and validity fields from the contract.
func (r *ResultRow) ApplyOutcome(outcome Outcome, validScored bool) {
	r.Outcome = outcome
	r.ValidScored = validScored
	r.Reward = 0
	if outcome == OutcomeSolved && validScored {
		r.Reward = 1
	}
}
