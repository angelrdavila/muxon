package impl

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

type checkpointTool struct{}

// NewCheckpoint creates the tool that undoes the session's latest changes.
func NewCheckpoint() tools.Tool { return checkpointTool{} }

func (checkpointTool) Name() string { return "checkpoint" }

func (checkpointTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "checkpoint",
		Description: "Undo your latest batch of file changes. list shows the files, restore puts them back; repeat restore to go further back",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["list","restore"]}},"required":["action"]}`),
	}
}

type checkpointArgs struct {
	Action string `json:"action"`
}

func (checkpointTool) Run(_ context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a checkpointArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "checkpoint", "invalid args"), nil
	}
	if a.Action != "list" && a.Action != "restore" {
		return tools.Fail(env, "checkpoint", "unknown action; use list or restore"), nil
	}
	if a.Action == "restore" && env.BenchmarkPolicy.Enabled() {
		return tools.Fail(env, "checkpoint", "checkpoint restore disabled in benchmark mode"), nil
	}
	if env.Checkpoints == nil {
		return tools.Fail(env, "checkpoint", "checkpoints are unavailable"), nil
	}
	files, err := env.Checkpoints.Latest()
	if err != nil {
		return tools.Fail(env, "checkpoint", err.Error()), nil
	}
	if a.Action == "list" {
		return tools.OK(env, "checkpoint", "restore would put back:\n"+strings.Join(files, "\n"), 0, 0), nil
	}
	approvals := make([]tools.MutationApproval, 0, len(files))
	for _, name := range files {
		approval, err := env.ApproveMutation(name)
		if err != nil {
			return tools.Fail(env, "checkpoint", err.Error()), nil
		}
		approvals = append(approvals, approval)
	}
	res, err := env.Checkpoints.Undo()
	if err != nil {
		return tools.Fail(env, "checkpoint", err.Error()), nil
	}
	for _, approval := range approvals {
		approval.Record(env.Session)
	}
	env.Workspace.NoteMutation(res.Restored...)
	text := "restored:\n" + strings.Join(res.Restored, "\n")
	if len(res.Unsaved) > 0 {
		text += "\nnot restored, because there is no earlier copy:\n" + strings.Join(res.Unsaved, "\n")
	}
	return tools.OK(env, "checkpoint", text, 0, 0), nil
}
