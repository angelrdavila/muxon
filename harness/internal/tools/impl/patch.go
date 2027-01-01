package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/patch"
)

// Edit formats accepted by the patch tool. EditFormatAny leaves the choice to
// the model.
const (
	EditFormatAny           = ""
	EditFormatSearchReplace = "search_replace"
	EditFormatUDiff         = "udiff"
)

type patchTool struct {
	format string
}

// NewPatch returns the default patch tool accepting both edit formats.
func NewPatch() tools.Tool { return NewPatchFormat(EditFormatAny) }

// NewPatchFormat returns a patch tool constrained to one edit format. The
// constraint is visible in the rendered tool spec so a model with a different
// edit format receives a different request.
func NewPatchFormat(format string) tools.Tool {
	return &patchTool{format: normalizedEditFormat(format)}
}

func normalizedEditFormat(format string) string {
	switch strings.ToLower(strings.TrimSpace(format)) {
	case EditFormatUDiff:
		return EditFormatUDiff
	case EditFormatSearchReplace:
		return EditFormatSearchReplace
	default:
		return EditFormatAny
	}
}

// replacementsSchema names the keys of each replacement. Without them a model
// has to guess, and most models guess another harness's names.
const replacementsSchema = `{"type":"array","minItems":1,"description":"Edits applied in order","items":{"type":"object","properties":{"search":{"type":"string","minLength":1,"description":"Exact current text, including indentation; must appear once in the file"},"replace":{"type":"string","description":"Text to put in its place"}},"required":["search","replace"]}}`

func (p patchTool) Name() string { return "patch" }

func (p patchTool) Spec() tools.Spec {
	description := "Patch a file using search_replace or udiff"
	parameters := `{"type":"object","properties":{"path":{"type":"string"},"format":{"type":"string"},"diff":{"type":"string"},"replacements":` + replacementsSchema + `},"required":["path"]}`
	switch p.format {
	case EditFormatSearchReplace:
		description = "Patch a file with search/replace blocks; format must be search_replace"
		parameters = `{"type":"object","properties":{"path":{"type":"string"},"format":{"type":"string","enum":["search_replace"]},"replacements":` + replacementsSchema + `},"required":["path","replacements"]}`
	case EditFormatUDiff:
		description = "Patch a file with a unified diff; format must be udiff"
		parameters = `{"type":"object","properties":{"path":{"type":"string"},"format":{"type":"string","enum":["udiff"]},"diff":{"type":"string","minLength":1}},"required":["path","diff"]}`
	}
	return tools.Spec{Name: "patch", Description: description, Parameters: json.RawMessage(parameters)}
}

type patchArgs struct {
	Path         string              `json:"path"`
	Format       string              `json:"format"`
	Diff         string              `json:"diff"`
	Replacements []patch.Replacement `json:"replacements"`
}

func (p patchTool) resolveFormat(requested string) (string, error) {
	format := strings.ToLower(strings.TrimSpace(requested))
	if format == "" {
		format = p.format
	}
	if format == "" {
		format = EditFormatSearchReplace
	}
	if p.format != EditFormatAny && format != p.format {
		return "", fmt.Errorf("patch format %q is disabled; use %q", format, p.format)
	}
	return format, nil
}

func applyPatch(format, current string, a patchArgs) ([]byte, string, error) {
	switch format {
	case EditFormatSearchReplace:
		if len(a.Replacements) == 0 {
			return nil, "", errors.New("search_replace requires at least one replacement")
		}
		for i, r := range a.Replacements {
			if r.Search == "" {
				return nil, "", fmt.Errorf(`replacement %d has no search text; send {"search": "current text", "replace": "new text"}`, i+1)
			}
		}
		return patch.ApplySearchReplace(current, a.Replacements)
	case EditFormatUDiff:
		if strings.TrimSpace(a.Diff) == "" {
			return nil, "", errors.New("udiff requires a non-empty diff")
		}
		return patch.ApplyUDiff(current, a.Diff)
	default:
		return nil, "", errors.New("unknown patch format")
	}
}

func (p patchTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a patchArgs
	_ = env.EnsureSecurity()
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "patch", "invalid patch args"), nil
	}
	format, err := p.resolveFormat(a.Format)
	if err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	if env.Policy.DenyRead(a.Path) {
		return tools.Fail(env, "patch", security.DenyReadMessage), nil
	}
	approval, err := env.ApproveMutation(a.Path)
	if err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	if err := env.Workspace.CheckFresh(a.Path); err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	cur, err := env.Workspace.ReadFile(a.Path)
	if err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	newContent, strategy, err := applyPatch(format, string(cur), a)
	if err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	if err := env.SaveCheckpoint(a.Path); err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	if err := env.Workspace.WriteFile(a.Path, newContent); err != nil {
		return tools.Fail(env, "patch", err.Error()), nil
	}
	approval.Record(env.Session)
	res := tools.OK(env, "patch", "patched "+a.Path+" ("+strategy+")", 0, 0)
	res.ApplyStrategy = strategy
	return res, nil
}
