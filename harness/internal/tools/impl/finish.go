package impl

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// FinishAsks says what else finish asks the model for.
type FinishAsks struct {
	// Affected asks for the project's command for affected tests.
	Affected bool
	// Tests asks for filters of tests, and TestsCommand for a command that runs them.
	Tests, TestsCommand bool
}

type finishTool struct{ asks FinishAsks }

// NewFinish returns the tool that ends a goal.
func NewFinish() tools.Tool { return NewFinishAsking(FinishAsks{}) }

// NewFinishAsking is [NewFinish] with more arguments.
func NewFinishAsking(asks FinishAsks) tools.Tool { return &finishTool{asks: asks} }

func (finishTool) Name() string { return "finish" }

const (
	affectedParameter = `,"affected_command":{"type":"string","description":"Only if the project's own docs, CI config or build files name a command that runs just the tests that a change affects: that command. {base} in it stands for the commit before the change, and {files} for the changed files. Leave it out if you have not seen one"}`
	reasonParameter   = `,"tests_reason":{"type":"string","description":"Why these tests cover the change, in one sentence for the user"}`
	testsParameter    = `,"tests":{"type":"array","items":{"type":"string"},"description":"Only when the full check is too slow: the tests that cover the change, one filter of the test tool each"}` + reasonParameter
	commandParameter  = `,"tests_command":{"type":"string","description":"Only when the full check is too slow: one command that runs just the tests that cover the change"}` + reasonParameter
)

func (f finishTool) Spec() tools.Spec {
	more := ""
	if f.asks.Affected {
		more += affectedParameter
	}
	switch {
	case f.asks.Tests:
		more += testsParameter
	case f.asks.TestsCommand:
		more += commandParameter
	}
	return tools.Spec{
		Name:        "finish",
		Description: "Mark the goal complete",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"},"verify_command":{"type":"string","description":"Only when muxon asks for it: the project's own command that checks the change"},"preexisting_failures":{"type":"boolean","description":"Set to true only after muxon showed you a failed check, if your change did not cause the failures that are left and the goal isn't to fix them"}` + more + `},"required":["summary"]}`),
	}
}

type finishArgs struct {
	Summary       string `json:"summary"`
	VerifyCommand string `json:"verify_command"`
	// PreexistingFailures is the model's claim. The director accepts it only
	// for failures that an earlier check of the same goal showed.
	PreexistingFailures bool     `json:"preexisting_failures"`
	AffectedCommand     string   `json:"affected_command"`
	Tests               []string `json:"tests"`
	TestsCommand        string   `json:"tests_command"`
	TestsReason         string   `json:"tests_reason"`
}

func (f finishTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a finishArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "finish", "invalid finish args"), nil
	}
	if env.Session == nil {
		return tools.Fail(env, "finish", "no session"), nil
	}
	if len(env.Session.OpenTodos) > 0 {
		return tools.Fail(env, "finish", "open todo items remain"), nil
	}
	env.Session.FinishSummary = a.Summary
	env.Session.VerifyProposal = a.VerifyCommand
	env.Session.PreexistingFailures = a.PreexistingFailures
	env.Session.AffectedProposal = ""
	if f.asks.Affected {
		env.Session.AffectedProposal = strings.TrimSpace(a.AffectedCommand)
	}
	picked := tools.PickedTests{Reason: strings.TrimSpace(a.TestsReason)}
	switch {
	case f.asks.Tests:
		picked.Tests = a.Tests
	case f.asks.TestsCommand:
		picked.Command = strings.TrimSpace(a.TestsCommand)
	}
	if !picked.Empty() {
		env.Session.Picked = picked
	}
	if env.Workspace.Changed() {
		env.Session.PendingVerify = true
		return tools.OK(env, "finish", "pending verify", 0, 0), nil
	}
	return tools.OK(env, "finish", "done", 0, 0), nil
}
