package impl

import (
	"context"
	"encoding/json"
	"errors"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

const (
	maxSearchHits   = 50
	maxPreviewChars = 200
)

type searchTool struct{}

func NewSearch() tools.Tool { return &searchTool{} }

func (searchTool) Name() string { return "search" }

func (searchTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "search",
		Description: "Search file contents with a regular expression",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"pattern":{"type":"string"},"path":{"type":"string"},"glob":{"type":"string"},"max_hits":{"type":"integer"}},"required":["pattern"]}`),
	}
}

type searchArgs struct {
	Pattern string `json:"pattern"`
	Path    string `json:"path"`
	Glob    string `json:"glob"`
	MaxHits int    `json:"max_hits"`
}

func (searchTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a searchArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "search", "invalid search args"), nil
	}
	searchPath := a.Path
	if searchPath == "" {
		searchPath = "."
	}
	resolvedPath, err := tools.ResolveWorkspacePath(env.Workspace, searchPath)
	if err != nil {
		return tools.Fail(env, "search", err.Error()), nil
	}
	searchPath, err = filepath.Rel(env.Workspace.Root(), resolvedPath)
	if err != nil {
		return tools.Fail(env, "search", err.Error()), nil
	}
	if env.Policy.DenyRead(searchPath) {
		return tools.Fail(env, "search", security.DenyReadMessage), nil
	}
	limit := a.MaxHits
	if limit <= 0 || limit > maxSearchHits {
		limit = maxSearchHits
	}
	var lines []string
	if _, lookErr := exec.LookPath("rg"); lookErr == nil {
		lines, err = ripgrep(ctx, env, a, searchPath, limit)
	} else {
		lines, err = searchFiles(ctx, env, resolvedPath, a.Pattern, a.Glob, limit)
	}
	if err != nil {
		return tools.Fail(env, "search", err.Error()), nil
	}
	return tools.OK(env, "search", formatSearchHits(lines), 0, 0), nil
}

func ripgrep(ctx context.Context, env *tools.Env, a searchArgs, searchPath string, limit int) ([]string, error) {
	out, code, err := subproc.Run(ctx, env.Workspace.Root(), ripgrepArgs(a, searchPath, limit), nil)
	if err != nil {
		return nil, err
	}
	if code > 1 {
		return nil, errors.New(strings.TrimSpace(string(out)))
	}
	return filterSearchLines(env, string(out), limit), nil
}

// ripgrepArgs always asks for file names, because filterSearchLines needs them
// to apply the deny list and rg omits them when it searches a single file. Mock-ups are
// ignored only to keep them out of commits.
func ripgrepArgs(a searchArgs, searchPath string, limit int) []string {
	argv := []string{"rg", "--no-heading", "--with-filename", "--line-number", "--max-count", strconv.Itoa(limit)}
	if a.Glob != "" {
		argv = append(argv, "--glob", a.Glob)
	}
	if mockup.Named(searchPath) {
		argv = append(argv, "--no-ignore")
	}
	return append(argv, "--regexp", a.Pattern, "--", searchPath)
}

func filterSearchLines(env *tools.Env, raw string, limit int) []string {
	var kept []string
	for _, line := range strings.Split(strings.TrimSpace(raw), "\n") {
		if line == "" {
			continue
		}
		path := searchLinePath(line)
		if path == "" {
			continue
		}
		if env.Policy.DenyRead(path) {
			continue
		}
		if env.Ignore != nil && env.Ignore.SkipInSearchList(path) {
			continue
		}
		kept = append(kept, line)
		if len(kept) >= limit {
			break
		}
	}
	return kept
}

func searchLinePath(line string) string {
	i := strings.Index(line, ":")
	if i <= 0 {
		return ""
	}
	return line[:i]
}

func formatSearchHits(lines []string) string {
	var b strings.Builder
	for _, line := range lines {
		preview := line
		if len(preview) > maxPreviewChars {
			preview = preview[:maxPreviewChars] + "..."
		}
		b.WriteString(preview)
		b.WriteByte('\n')
	}
	return b.String()
}
