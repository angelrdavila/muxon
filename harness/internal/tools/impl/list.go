package impl

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const maxListEntries = 200

type listTool struct{}

func NewList() tools.Tool { return &listTool{} }

func (listTool) Name() string { return "list" }

func (listTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "list",
		Description: "List a directory, or the files under it that match a glob",
		Parameters:  json.RawMessage(`{"type":"object","properties":{"path":{"type":"string","description":"Directory to list; defaults to the project root"},"glob":{"type":"string","description":"File pattern such as *.go or src/**/*.ts"}}}`),
	}
}

type listArgs struct {
	Path string `json:"path"`
	Glob string `json:"glob"`
}

func (listTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a listArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "list", "invalid list args"), nil
	}
	if strings.TrimSpace(a.Path) == "" {
		a.Path = "."
	}
	abs, err := env.Workspace.Resolve(a.Path)
	if err != nil {
		return tools.Fail(env, "list", err.Error()), nil
	}
	st, err := os.Stat(abs)
	if err != nil {
		return tools.Fail(env, "list", err.Error()), nil
	}
	if !st.IsDir() {
		return tools.Fail(env, "list", "not a directory"), nil
	}
	if a.Glob != "" {
		names, err := globFiles(ctx, env, abs, a.Glob)
		if err != nil {
			return tools.Fail(env, "list", err.Error()), nil
		}
		return tools.OK(env, "list", strings.Join(names, "\n"), 0, maxListEntries), nil
	}
	entries, err := os.ReadDir(abs)
	if err != nil {
		return tools.Fail(env, "list", err.Error()), nil
	}
	var rows []security.ListEntry
	for _, e := range entries {
		name := e.Name()
		rel := filepath.ToSlash(filepath.Join(a.Path, name))
		if env.Ignore != nil && env.Ignore.SkipInSearchList(rel) && !security.IsBulkDir(name) {
			continue
		}
		if security.IsBulkDir(name) {
			count := security.CountDirEntries(filepath.Join(abs, name))
			rows = append(rows, security.ListEntry{Name: rel + "/", Count: count})
			continue
		}
		rows = append(rows, security.ListEntry{Name: rel})
		if len(rows) >= maxListEntries {
			break
		}
	}
	rows = security.CollapseBulkEntries(rows)
	var names []string
	for _, r := range rows {
		names = append(names, r.Name)
	}
	body := strings.Join(names, "\n")
	return tools.OK(env, "list", body, 0, maxListEntries), nil
}

func globFiles(ctx context.Context, env *tools.Env, dir, glob string) ([]string, error) {
	match := compileGlob(glob)
	var names []string
	err := walkFiles(ctx, env, dir, func(_, rel string) error {
		if !match(rel) {
			return nil
		}
		names = append(names, rel)
		if len(names) >= maxListEntries {
			return filepath.SkipAll
		}
		return nil
	})
	return names, err
}
