package impl

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

type gitTool struct{ shell bool }

// NewGit creates the tool for everyday git actions. shell says that the model also has the
// shell tool, which the description then names for every other git command.
func NewGit(shell bool) tools.Tool { return &gitTool{shell: shell} }

func (gitTool) Name() string { return "git" }

func (g gitTool) Spec() tools.Spec {
	description := "status, diff, log, or commit. Never pushes."
	if g.shell {
		description = "status, diff, log, or commit. For any other git command, such as a push that the user asks for, run git with shell."
	}
	return tools.Spec{
		Name:        "git",
		Description: description,
		Parameters:  json.RawMessage(`{"type":"object","properties":{"action":{"type":"string"},"message":{"type":"string"},"paths":{"type":"array","items":{"type":"string"}}},"required":["action"]}`),
	}
}

type gitArgs struct {
	Action  string   `json:"action"`
	Message string   `json:"message"`
	Paths   []string `json:"paths"`
}

func (gitTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a gitArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "git", "invalid git args"), nil
	}
	if env.BenchmarkPolicy.Enabled() && (a.Action == "commit" || a.Action == "worktree") {
		return tools.Fail(env, "git", "metadata-writing git actions disabled in benchmark mode"), nil
	}
	switch a.Action {
	case "status":
		return gitRun(ctx, env, []string{"git", "status", "--porcelain"})
	case "diff":
		return gitRun(ctx, env, []string{"git", "diff"})
	case "log":
		return gitRun(ctx, env, []string{"git", "log", "-n", "5", "--oneline"})
	case "worktree":
		return tools.Fail(env, "git", "not available in this build"), nil
	case "commit":
		if env.Headless && !env.AllowGitCommit {
			return tools.Fail(env, "git", "commit disabled"), nil
		}
		if strings.TrimSpace(a.Message) == "" {
			return tools.Fail(env, "git", "commit requires a message"), nil
		}
		pol := security.NewPolicy()
		for _, p := range a.Paths {
			if pol.DenyRead(p) {
				return tools.Fail(env, "git", "path is on the secret deny list"), nil
			}
		}
		argv := []string{"git", "commit", "-m", a.Message}
		if len(a.Paths) == 0 {
			return tools.Fail(env, "git", "commit requires paths"), nil
		}
		add := append([]string{"git", "add", "--"}, a.Paths...)
		if _, _, err := runProjectCommand(ctx, env, add); err != nil {
			return tools.Fail(env, "git", err.Error()), nil
		}
		argv = append(argv, "--")
		argv = append(argv, a.Paths...)
		return gitRun(ctx, env, argv)
	default:
		return tools.Fail(env, "git", "unknown git action"), nil
	}
}

func gitRun(ctx context.Context, env *tools.Env, argv []string) (tools.Result, error) {
	out, code, err := runProjectCommand(ctx, env, argv)
	text := strings.TrimSpace(string(out))
	if err != nil {
		return tools.Fail(env, "git", err.Error()), nil
	}
	if code != 0 {
		return tools.Fail(env, "git", text), nil
	}
	return tools.OK(env, "git", text, 0, 0), nil
}
