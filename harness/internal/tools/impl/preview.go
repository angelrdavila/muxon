package impl

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/PLACEHOLDER/muxon/harness/internal/preview"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools/schema"
)

type previewTool struct{}

// NewPreview returns the tool that shows an HTML or Markdown file to the user.
func NewPreview() tools.Tool { return &previewTool{} }

func (previewTool) Name() string { return "preview" }

func (previewTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "preview",
		Description: "Show the user an HTML or Markdown file of the project, such as a mock-up or a document that you wrote",
		Parameters:  schema.FromStruct(previewArgs{}),
	}
}

type previewArgs struct {
	Path string `json:"path" jsonschema:"required"`
}

const (
	pageLimits = "The page gets nothing from the internet and has no storage. It can only use files from its own folder and below."

	shownText = `The user has this page now: %s
It loads again by itself when its files change.
` + pageLimits

	notShownText = `No user is here to look at it. Name this file at the end, so that they can open it: %s
` + pageLimits
)

func (previewTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a previewArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "preview", "invalid preview args"), nil
	}
	if env.ShowPreview == nil {
		file, err := preview.New(env.Workspace.Root(), env.Policy).Find(a.Path)
		if err != nil {
			return tools.Fail(env, "preview", err.Error()), nil
		}
		return tools.OK(env, "preview", fmt.Sprintf(notShownText, file), 0, 0), nil
	}
	address, err := env.ShowPreview(ctx, a.Path)
	if err != nil {
		return tools.Fail(env, "preview", err.Error()), nil
	}
	return tools.OK(env, "preview", fmt.Sprintf(shownText, address), 0, 0), nil
}
