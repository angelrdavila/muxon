package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/export"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/schema"
)

type exportTool struct {
	options func() (browser.Options, error)
}

// NewExport returns the tool that turns a document into a PDF or a Word file. options says
// which browser prints a PDF.
func NewExport(options func() (browser.Options, error)) tools.Tool {
	return &exportTool{options: options}
}

func (*exportTool) Name() string { return "export" }

func (*exportTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "export",
		Description: "Make a .docx or .pdf file from a file of the project. Markdown and text become either of them, " +
			"and HTML, pictures and Word files become a PDF. The extension of to says which. Write the content as Markdown first",
		Parameters: schema.FromStruct(exportArgs{}),
	}
}

type exportArgs struct {
	Path string `json:"path" jsonschema:"required"`
	To   string `json:"to" jsonschema:"required"`
}

func (t *exportTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a exportArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "export", "invalid export args"), nil
	}
	approval, err := env.ApproveMutation(a.To)
	if err != nil {
		return tools.Fail(env, "export", err.Error()), nil
	}
	target, err := env.Workspace.Resolve(a.To)
	if err != nil {
		return tools.Fail(env, "export", err.Error()), nil
	}
	if _, err := os.Lstat(target); err == nil && (!env.Workspace.Seen(a.To) || env.Workspace.CheckFresh(a.To) != nil) {
		return tools.Fail(env, "export", a.To+" is already there, and this goal did not make it. "+
			"Give another name, or delete it first if the user wants it replaced"), nil
	}
	content, err := t.export(ctx, env, a)
	if ctx.Err() != nil {
		return tools.Fail(env, "export", context.Cause(ctx).Error()), nil
	}
	if err != nil {
		return tools.Fail(env, "export", err.Error()), nil
	}
	if err := env.SaveCheckpoint(a.To); err != nil {
		return tools.Fail(env, "export", err.Error()), nil
	}
	if err := env.Workspace.WriteFile(a.To, content); err != nil {
		return tools.Fail(env, "export", err.Error()), nil
	}
	approval.Record(env.Session)
	return tools.OK(env, "export", fmt.Sprintf("wrote %s (%s). Call preview to show it to the user", a.To, preview.Size(int64(len(content)))), 0, 0), nil
}

func (t *exportTool) export(ctx context.Context, env *tools.Env, a exportArgs) ([]byte, error) {
	format, err := export.FormatOf(a.To)
	if err != nil {
		return nil, err
	}
	opt, err := t.options()
	if err != nil {
		return nil, fmt.Errorf("could not read how to start the browser: %w", err)
	}
	opt.ScrubKeys = env.ScrubKeys
	server := preview.New(env.Workspace.Root(), env.Policy)
	defer func() {
		if err := server.Close(); err != nil {
			slog.Warn("could not end an export", "err", err)
		}
	}()
	return export.File(ctx, server, a.Path, format, opt)
}
