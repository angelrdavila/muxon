package eval

import (
	"testing"
)

func TestClassifyOutcome(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name        string
		input       OutcomeInput
		want        Outcome
		validScored bool
	}{
		{name: "unscheduled", input: OutcomeInput{}, want: OutcomeNotRun},
		{name: "cancelled takes precedence over grading", input: OutcomeInput{Scheduled: true, Attempted: true, Cancelled: true, DirectorState: "done", GraderAttempted: true, GraderPassed: true}, want: OutcomeCancelled},
		{name: "budget before start", input: OutcomeInput{Scheduled: true, BudgetStopped: true}, want: OutcomeBudgetStopped},
		{name: "budget after start", input: OutcomeInput{Scheduled: true, Attempted: true, BudgetStopped: true, DirectorState: "failed"}, want: OutcomeBudgetStopped},
		{name: "agent timeout cannot be overwritten", input: OutcomeInput{Scheduled: true, Attempted: true, AgentTimeout: true, DirectorState: "done", GraderAttempted: true, GraderPassed: true}, want: OutcomeTimeout},
		{name: "provider error", input: OutcomeInput{Scheduled: true, Attempted: true, ProviderError: true}, want: OutcomeProviderError},
		{name: "runtime error", input: OutcomeInput{Scheduled: true, Attempted: true, RuntimeError: true}, want: OutcomeRuntimeError},
		{name: "director cap", input: OutcomeInput{Scheduled: true, Attempted: true, DirectorState: "failed", GraderAttempted: true, GraderPassed: true}, want: OutcomeAgentLimit},
		{name: "done requires grader", input: OutcomeInput{Scheduled: true, Attempted: true, DirectorState: "done"}, want: OutcomeRuntimeError},
		{name: "grader invalid", input: OutcomeInput{Scheduled: true, Attempted: true, DirectorState: "done", GraderAttempted: true, GraderInvalid: true}, want: OutcomeGraderInvalid},
		{name: "independent failure", input: OutcomeInput{Scheduled: true, Attempted: true, DirectorState: "done", GraderAttempted: true}, want: OutcomeUnsolved, validScored: true},
		{name: "solved", input: OutcomeInput{Scheduled: true, Attempted: true, DirectorState: "done", GraderAttempted: true, GraderPassed: true}, want: OutcomeSolved, validScored: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, valid := ClassifyOutcome(tt.input)
			if got != tt.want || valid != tt.validScored {
				t.Errorf("ClassifyOutcome(%+v) = (%q, %t), want (%q, %t)", tt.input, got, valid, tt.want, tt.validScored)
			}
		})
	}
}

func TestApplyOutcome(t *testing.T) {
	t.Parallel()
	row := ResultRow{Reward: 1, PatchValid: true}
	row.ApplyOutcome(OutcomeTimeout, false)
	if row.Reward != 0 || !row.PatchValid || row.ValidScored {
		t.Errorf("ApplyOutcome(timeout) row = %+v, want reward 0, patch_valid true, valid_scored false", row)
	}
	row.ApplyOutcome(OutcomeSolved, true)
	if row.Reward != 1 || !row.ValidScored {
		t.Errorf("ApplyOutcome(solved) row = %+v, want reward 1 and valid_scored true", row)
	}
}

func TestControlExpectationDefaults(t *testing.T) {
	t.Parallel()
	change := (ControlExpectation{}).WithDefaults()
	if change.Kind != ControlChangeRequired || change.Base != "fail" || change.NoOp != "fail" || change.Reference != "pass" || change.Wrong != "fail" {
		t.Errorf("change defaults = %+v", change)
	}
	fixed := (ControlExpectation{Kind: ControlAlreadyFixed}).WithDefaults()
	if fixed.Base != "pass" || fixed.NoOp != "pass" || fixed.Reference != "pass" || fixed.Wrong != "fail" {
		t.Errorf("already-fixed defaults = %+v", fixed)
	}
}
