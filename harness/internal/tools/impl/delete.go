package impl

import (
	"context"
	"encoding/json"
	"os"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

type deleteTool struct{}

func NewDelete() tools.Tool { return &deleteTool{} }

func (deleteTool) Name() string { return "delete" }

func (deleteTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "delete",
		Description: "Delete or move a file",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"dest":{"type":"string"}},"required":["path"]}`),
	}
}

type deleteArgs struct {
	Path string `json:"path"`
	Dest string `json:"dest"`
}

func (deleteTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a deleteArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "delete", "invalid delete args"), nil
	}
	if env.Policy.DenyRead(a.Path) {
		return tools.Fail(env, "delete", security.DenyReadMessage), nil
	}
	source, err := env.ApproveMutation(a.Path)
	if err != nil {
		return tools.Fail(env, "delete", err.Error()), nil
	}
	if a.Dest != "" {
		destination, err := env.ApproveMutation(a.Dest)
		if err != nil {
			return tools.Fail(env, "delete", err.Error()), nil
		}
		if env.Checkpoints != nil {
			if err := env.Checkpoints.SaveMove(a.Path, a.Dest); err != nil {
				return tools.Fail(env, "delete", err.Error()), nil
			}
		}
		if err := os.Rename(source.AbsPath, destination.AbsPath); err != nil {
			return tools.Fail(env, "delete", err.Error()), nil
		}
		source.Record(env.Session)
		destination.Record(env.Session)
		return deleted(env, "moved "+a.Path+" to "+a.Dest, a.Path, a.Dest), nil
	}
	st, err := os.Stat(source.AbsPath)
	if err != nil {
		return tools.Fail(env, "delete", err.Error()), nil
	}
	if st.IsDir() {
		entries, err := os.ReadDir(source.AbsPath)
		if err != nil {
			return tools.Fail(env, "delete", err.Error()), nil
		}
		if len(entries) > 0 {
			return tools.Fail(env, "delete", "directory not empty"), nil
		}
		if err := env.SaveCheckpoint(a.Path); err != nil {
			return tools.Fail(env, "delete", err.Error()), nil
		}
		if err := os.Remove(source.AbsPath); err != nil {
			return tools.Fail(env, "delete", err.Error()), nil
		}
		source.Record(env.Session)
		return deleted(env, "removed directory "+a.Path, a.Path), nil
	}
	if err := env.SaveCheckpoint(a.Path); err != nil {
		return tools.Fail(env, "delete", err.Error()), nil
	}
	if err := os.Remove(source.AbsPath); err != nil {
		return tools.Fail(env, "delete", err.Error()), nil
	}
	source.Record(env.Session)
	return deleted(env, "removed "+a.Path, a.Path), nil
}

func deleted(env *tools.Env, msg string, paths ...string) tools.Result {
	if env.Workspace != nil {
		env.Workspace.NoteMutation(paths...)
	}
	return tools.OK(env, "delete", msg, 0, 0)
}
