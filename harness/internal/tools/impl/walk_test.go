package impl

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

func toolEnv(t *testing.T, files map[string]string) *tools.Env {
	t.Helper()
	dir := t.TempDir()
	for name, content := range files {
		path := filepath.Join(dir, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	ws, err := workspace.Open(dir)
	if err != nil {
		t.Fatal(err)
	}
	return &tools.Env{Workspace: ws, Trusted: true, Session: &tools.SessionState{}}
}

func runTool(t *testing.T, tool tools.Tool, env *tools.Env, args string) tools.Result {
	t.Helper()
	res, err := tool.Run(context.Background(), env, json.RawMessage(args))
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func resultLines(res tools.Result) []string {
	var lines []string
	for _, line := range strings.Split(filepath.ToSlash(res.Text), "\n") {
		if line = strings.TrimPrefix(strings.TrimSpace(line), "./"); line != "" && !strings.Contains(line, "tool_result") {
			lines = append(lines, line)
		}
	}
	slices.Sort(lines)
	return lines
}

func searchProject() map[string]string {
	return map[string]string{
		"a.go":                 "package a\n\nfunc Sum() {}\n",
		"sub/b.go":             "package sub\r\n// Sum adds\r\n",
		"sub/c.py":             "Sum = 1\n",
		"sub/deep/d.ts":        "const Sum = 1",
		".env":                 "KEY=Sum\n",
		".hidden/e.go":         "// Sum\n",
		"node_modules/f/f.go":  "// Sum\n",
		"skipped/g.go":         "// Sum\n",
		"image.bin":            "\x00Sum\n",
		".gitignore":           "skipped/\n",
		"dash.txt":             "use -Sum here\n",
		"sub/deep/nothing.txt": "",
	}
}

func searchCases() map[string]struct {
	args string
	want []string
} {
	return map[string]struct {
		args string
		want []string
	}{
		"whole project": {`{"pattern":"Sum"}`, []string{"a.go:3:func Sum() {}", "dash.txt:1:use -Sum here", "sub/b.go:2:// Sum adds", "sub/c.py:1:Sum = 1", "sub/deep/d.ts:1:const Sum = 1"}},
		"regexp":        {`{"pattern":"^func\\s+\\w+"}`, []string{"a.go:3:func Sum() {}"}},
		"directory":     {`{"pattern":"Sum","path":"sub/deep"}`, []string{"sub/deep/d.ts:1:const Sum = 1"}},
		"single file":   {`{"pattern":"Sum","path":"a.go"}`, []string{"a.go:3:func Sum() {}"}},
		"name glob":     {`{"pattern":"Sum","glob":"*.go"}`, []string{"a.go:3:func Sum() {}", "sub/b.go:2:// Sum adds"}},
		"path glob":     {`{"pattern":"Sum","glob":"sub/**/*.ts"}`, []string{"sub/deep/d.ts:1:const Sum = 1"}},
		"brace glob":    {`{"pattern":"Sum","glob":"*.{py,ts}"}`, []string{"sub/c.py:1:Sum = 1", "sub/deep/d.ts:1:const Sum = 1"}},
		"excluded glob": {`{"pattern":"Sum","glob":"!*.{go,txt}"}`, []string{"sub/c.py:1:Sum = 1", "sub/deep/d.ts:1:const Sum = 1"}},
		"leading dash":  {`{"pattern":"-Sum"}`, []string{"dash.txt:1:use -Sum here"}},
		"no match":      {`{"pattern":"absent"}`, nil},
	}
}

func testSearch(t *testing.T) {
	t.Helper()
	env := toolEnv(t, searchProject())
	for name, tc := range searchCases() {
		t.Run(name, func(t *testing.T) {
			res := runTool(t, NewSearch(), env, tc.args)
			if got := resultLines(res); !res.OK || !slices.Equal(got, tc.want) {
				t.Fatalf("ok = %t, hits = %q, want %q", res.OK, got, tc.want)
			}
		})
	}
	t.Run("secret file", func(t *testing.T) {
		if res := runTool(t, NewSearch(), env, `{"pattern":"KEY","path":".env"}`); res.OK || strings.Contains(res.Text, "KEY=") {
			t.Fatalf("result = %+v, want a refusal without contents", res)
		}
	})
	t.Run("invalid pattern", func(t *testing.T) {
		if res := runTool(t, NewSearch(), env, `{"pattern":"("}`); res.OK || res.Text == "" {
			t.Fatalf("result = %+v, want an explained failure", res)
		}
	})
	t.Run("limit", func(t *testing.T) {
		if got := resultLines(runTool(t, NewSearch(), env, `{"pattern":"Sum","max_hits":2}`)); len(got) != 2 {
			t.Fatalf("hits = %q, want 2", got)
		}
	})
}

func TestSearchWithoutRipgrep(t *testing.T) {
	t.Setenv("PATH", "")
	testSearch(t)
}

func TestSearchWithRipgrep(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("rg"); err != nil {
		t.Skip("rg not installed")
	}
	testSearch(t)
}

func TestListDefaultsToProjectRoot(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, map[string]string{"a.go": "", "sub/b.go": ""})
	for _, args := range []string{`{}`, `{"path":""}`, `{"path":"."}`} {
		res := runTool(t, NewList(), env, args)
		if got := resultLines(res); !res.OK || !slices.Equal(got, []string{"a.go", "sub"}) {
			t.Errorf("list %s: ok = %t, names = %q", args, res.OK, got)
		}
	}
}

func TestListExpandsGlob(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, searchProject())
	tests := map[string][]string{
		`{"glob":"*.go"}`:               {"a.go", "sub/b.go"},
		`{"path":"sub","glob":"*.go"}`:  {"sub/b.go"},
		`{"glob":"sub/**/*.{ts,txt}"}`:  {"sub/deep/d.ts", "sub/deep/nothing.txt"},
		`{"path":"sub","glob":"*.zig"}`: nil,
	}
	for args, want := range tests {
		res := runTool(t, NewList(), env, args)
		if got := resultLines(res); !res.OK || !slices.Equal(got, want) {
			t.Errorf("list %s: ok = %t, names = %q, want %q", args, res.OK, got, want)
		}
	}
}
