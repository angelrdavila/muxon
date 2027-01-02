package impl

import (
	"context"
	"encoding/json"

	"github.com/angelrdavila/muxon/harness/internal/index"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// repoMapBytes is the most that one call returns.
const repoMapBytes = 16000

type repoMapTool struct{}

func NewRepoMap() tools.Tool { return &repoMapTool{} }

func (repoMapTool) Name() string { return "repo-map" }

func (repoMapTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "repo-map",
		Description: "Functions and types in the repo, found by pattern in any language, as path: name:line. The most used files come first",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"}}}`),
	}
}

type repoMapArgs struct {
	Path string `json:"path"`
}

func (repoMapTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a repoMapArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "repo-map", "invalid args"), nil
	}
	m, err := index.LoadOrBuild(env.Workspace.Root(), "", env.Ignore, env.Policy)
	if err != nil {
		return tools.Fail(env, "repo-map", err.Error()), nil
	}
	if m = m.Under(a.Path); m.Empty() {
		return tools.OK(env, "repo-map", "No text files here that the map may show.", 0, 0), nil
	}
	return tools.OK(env, "repo-map", m.Render(repoMapBytes), 0, 0), nil
}
