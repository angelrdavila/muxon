package impl

import (
	"bytes"
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	ignore "github.com/sabhiram/go-gitignore"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// maxSearchFileBytes keeps generated files from dominating the built-in search.
const maxSearchFileBytes = 5 << 20

const binarySniffBytes = 8000

// walkFiles calls visit for each regular file at or under start, in lexical
// order, with its absolute path and its slash-separated path from the workspace
// root. Like ripgrep it skips hidden, ignored, and linked entries, but a hidden
// start is still walked. visit may return filepath.SkipAll to stop early.
func walkFiles(ctx context.Context, env *tools.Env, start string, visit func(abs, rel string) error) error {
	return filepath.WalkDir(start, func(path string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		if err != nil {
			if path == start {
				return err
			}
			return nil
		}
		rel, err := filepath.Rel(env.Workspace.Root(), path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		hidden := path != start && strings.HasPrefix(d.Name(), ".")
		ignored := env.Ignore.SkipInSearchList(rel)
		if d.IsDir() {
			ignored = env.Ignore.SkipDir(rel)
		}
		if hidden || env.Policy.DenyRead(rel) || ignored {
			if d.IsDir() {
				return filepath.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		return visit(path, rel)
	})
}

// searchFiles is the search used when ripgrep is not installed. It returns up to
// limit hits as path:line:text.
func searchFiles(ctx context.Context, env *tools.Env, start, pattern, glob string, limit int) ([]string, error) {
	re, err := regexp.Compile(pattern)
	if err != nil {
		return nil, fmt.Errorf("invalid pattern: %w", err)
	}
	match := func(string) bool { return true }
	if glob != "" {
		match = compileGlob(glob)
	}
	var hits []string
	err = walkFiles(ctx, env, start, func(abs, rel string) error {
		if !match(rel) {
			return nil
		}
		for i, line := range textLines(abs) {
			if !re.MatchString(line) {
				continue
			}
			hits = append(hits, fmt.Sprintf("%s:%d:%s", rel, i+1, line))
			if len(hits) >= limit {
				return filepath.SkipAll
			}
		}
		return nil
	})
	return hits, err
}

// textLines returns nil for files that are unreadable, binary, or too large.
func textLines(abs string) []string {
	info, err := os.Stat(abs)
	if err != nil || info.Size() > maxSearchFileBytes {
		return nil
	}
	b, err := os.ReadFile(abs)
	if err != nil || bytes.IndexByte(b[:min(len(b), binarySniffBytes)], 0) >= 0 {
		return nil
	}
	text := strings.TrimSuffix(strings.ReplaceAll(string(b), "\r\n", "\n"), "\n")
	if text == "" {
		return nil
	}
	return strings.Split(text, "\n")
}

// compileGlob matches workspace paths the way ripgrep's --glob does: a pattern
// without a slash matches at any depth, {a,b} lists alternatives, and a leading
// ! excludes.
func compileGlob(glob string) func(rel string) bool {
	pattern, negate := strings.CutPrefix(filepath.ToSlash(strings.TrimSpace(glob)), "!")
	pattern = strings.TrimPrefix(pattern, "./")
	rules := ignore.CompileIgnoreLines(expandBraces(pattern)...)
	return func(rel string) bool { return rules.MatchesPath(rel) != negate }
}

func expandBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open < 0 {
		return []string{pattern}
	}
	length := strings.IndexByte(pattern[open:], '}')
	if length < 0 {
		return []string{pattern}
	}
	var out []string
	for _, option := range strings.Split(pattern[open+1:open+length], ",") {
		out = append(out, expandBraces(pattern[:open]+option+pattern[open+length+1:])...)
	}
	return out
}
