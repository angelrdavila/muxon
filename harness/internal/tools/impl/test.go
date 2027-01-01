package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

type testTool struct{}

func NewTest() tools.Tool { return &testTool{} }

func (testTool) Name() string { return "test" }

func (testTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "test",
		Description: "Run one filtered test. Does not mark the goal verified.",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"filter":{"type":"string"}},"required":["filter"]}`),
	}
}

type testArgs struct {
	Filter string `json:"filter"`
}

func (testTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	if env == nil {
		return tools.Result{OK: false, Text: "workspace is not trusted"}, nil
	}
	if !env.Trusted {
		return tools.Fail(env, "test", "workspace is not trusted"), nil
	}
	if env.FilterCommand == "" || !strings.Contains(env.FilterCommand, "{filter}") {
		return tools.Fail(env, "test", "filter_command is not configured"), nil
	}
	var a testArgs
	if err := json.Unmarshal(args, &a); err != nil || strings.TrimSpace(a.Filter) == "" {
		return tools.Fail(env, "test", "filter is required"), nil
	}
	if strings.ContainsAny(a.Filter, " \t\n") {
		return tools.Fail(env, "test", "filter must be one token"), nil
	}
	fields := verifier.SplitCommand(env.FilterCommand)
	argv := make([]string, len(fields))
	for i, f := range fields {
		argv[i] = strings.ReplaceAll(f, "{filter}", a.Filter)
	}
	release, err := env.TakeTurn.Wait(ctx, argv, env.ProjectCommandTimeout())
	if err != nil {
		return tools.Fail(env, "test", "cancelled before it started"), nil
	}
	defer release()
	out, code, err := runProjectCommand(ctx, env, argv)
	if err != nil {
		return tools.Fail(env, "test", err.Error()), nil
	}
	text := strings.TrimSpace(string(out))
	if code != 0 {
		return tools.Fail(env, "test", text), nil
	}
	return tools.OK(env, "test", text, 0, 0), nil
}

// runProjectCommand runs a command that the project, not the model, defined. An
// error means that it did not start or did not exit in time.
func runProjectCommand(ctx context.Context, env *tools.Env, argv []string) ([]byte, int, error) {
	timeout := env.ProjectCommandTimeout()
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	out, code, err := subproc.Output(runCtx, argv, subproc.Options{Dir: env.Workspace.Root(), Yield: true})
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		err = fmt.Errorf("stopped after %s without exiting\n%s", timeout, commandOutput(string(out)))
	}
	return out, code, err
}
