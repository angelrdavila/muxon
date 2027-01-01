package impl

import (
	"context"
	"encoding/json"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

type finishTool struct{}

func NewFinish() tools.Tool { return &finishTool{} }

func (finishTool) Name() string { return "finish" }

func (finishTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "finish",
		Description: "Mark the goal complete",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"summary":{"type":"string"},"verify_command":{"type":"string","description":"Only when muxon asks for it: the project's own command that checks the change"},"preexisting_failures":{"type":"boolean","description":"Set to true only after muxon showed you a failed check, if your change did not cause the failures that are left and the goal isn't to fix them"}},"required":["summary"]}`),
	}
}

type finishArgs struct {
	Summary       string `json:"summary"`
	VerifyCommand string `json:"verify_command"`
	// PreexistingFailures is the model's claim. The director accepts it only
	// for failures that an earlier check of the same goal showed.
	PreexistingFailures bool `json:"preexisting_failures"`
}

func (finishTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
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
	if env.Workspace.Changed() {
		env.Session.PendingVerify = true
		return tools.OK(env, "finish", "pending verify", 0, 0), nil
	}
	return tools.OK(env, "finish", "done", 0, 0), nil
}
