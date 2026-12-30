package impl

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const mockupPage = ".muxon/mockups/zorp/index.html"

func TestPreviewShowsAPageToTheUser(t *testing.T) {
	env := toolEnv(t, nil)
	var shown []string
	env.ShowPreview = func(_ context.Context, path string) (string, error) {
		if path != "docs/zorp.html" {
			return "", errors.New("no such page")
		}
		shown = append(shown, path)
		return "http://127.0.0.1:1/zorp/", nil
	}
	res := runTool(t, NewPreview(), env, `{"path":"docs/zorp.html"}`)
	for _, want := range []string{"http://127.0.0.1:1/zorp/", "loads again by itself", "nothing from the internet", "no storage"} {
		if !res.OK || !strings.Contains(res.Text, want) {
			t.Errorf("result = %+v, want %q in it", res, want)
		}
	}
	if len(shown) != 1 {
		t.Errorf("shown = %q", shown)
	}
	for _, args := range []string{`{"path":"gone.html"}`, `{}`, `{"path":3}`} {
		if res := runTool(t, NewPreview(), env, args); res.OK {
			t.Errorf("preview %s = %+v, want a failure", args, res)
		}
	}
}

func TestPreviewWithoutAUserNamesThePath(t *testing.T) {
	env := toolEnv(t, map[string]string{
		"docs/index.html": "<p>zorp", "docs/zorp.md": "# Zorp", "notes.txt": "zorp", ".env": "<html>", mockupPage: "<p>zorp",
	})
	for _, tt := range []struct {
		path, want string
		ok         bool
	}{
		{"docs/index.html", "docs/index.html", true},
		{"./docs/", "docs/index.html", true},
		{mockupPage, mockupPage, true},
		{"docs/zorp.md", "docs/zorp.md", true},
		{"gone.html", "gone.html", false},
		{"../zorp.html", "inside it", false},
		{"notes.txt", "not an HTML or Markdown file", false},
		{".env", "", false},
		{"", "", false},
	} {
		res := runToolArgs(t, NewPreview(), env, map[string]any{"path": tt.path})
		if res.OK != tt.ok || !strings.Contains(res.Text, tt.want) || strings.Contains(res.Text, "http") {
			t.Errorf("preview %q = %+v, want ok %t with %q and no address", tt.path, res, tt.ok, tt.want)
		}
		if strings.Contains(res.Text, env.Workspace.Root()) {
			t.Errorf("preview %q names the folder of the user:\n%s", tt.path, res.Text)
		}
	}
}

// TestModelWorksOnMockups covers a project that ignores .muxon, as most do, and one that
// does not.
func TestModelWorksOnMockups(t *testing.T) {
	for _, ignored := range []string{"", ".muxon/\n", "*.html\nzorp\n"} {
		t.Run(ignored, func(t *testing.T) {
			env := toolEnv(t, map[string]string{".gitignore": ignored, ".muxon/sessions/s/zorp.txt": "blue", "main.zz": "blue"})
			if res := runToolArgs(t, NewWrite(), env, map[string]any{"path": mockupPage, "content": "<p class=blue>zorp</p>\n"}); !res.OK {
				t.Fatalf("write = %+v", res)
			}
			if got := resultLines(runTool(t, NewList(), env, `{"path":".muxon/mockups"}`)); len(got) != 1 || got[0] != ".muxon/mockups/zorp" {
				t.Errorf("list = %q", got)
			}
			if got := resultLines(runTool(t, NewList(), env, `{"path":".muxon/mockups","glob":"*.html"}`)); len(got) != 1 || got[0] != mockupPage {
				t.Errorf("list with a glob = %q", got)
			}
			for _, rg := range []bool{true, false} {
				if !rg {
					t.Setenv("PATH", t.TempDir())
				}
				got := resultLines(runTool(t, NewSearch(), env, `{"pattern":"blue","path":".muxon/mockups"}`))
				if len(got) != 1 || got[0] != mockupPage+":1:<p class=blue>zorp</p>" {
					t.Errorf("search with ripgrep %t = %q", rg, got)
				}
				if got := resultLines(runTool(t, NewSearch(), env, `{"pattern":"blue"}`)); len(got) != 1 || got[0] != "main.zz:1:blue" {
					t.Errorf("search of the project with ripgrep %t = %q", rg, got)
				}
			}
			if res := runToolArgs(t, NewRead(), env, map[string]any{"path": mockupPage, "start_line": 1, "end_line": 9}); !res.OK || !strings.Contains(res.Text, "zorp") {
				t.Errorf("read = %+v", res)
			}
			res := runToolArgs(t, NewPatchFormat(EditFormatSearchReplace), env, map[string]any{
				"path": mockupPage, "replacements": []map[string]string{{"search": "blue", "replace": "green"}},
			})
			if text, err := os.ReadFile(filepath.Join(env.Workspace.Root(), mockupPage)); !res.OK || err != nil || !strings.Contains(string(text), "green") {
				t.Errorf("patch = %+v, the page is %q, %v", res, text, err)
			}
			if env.Workspace.Changed() || len(env.Session.ProtectedFilesChanged) > 0 {
				t.Errorf("Changed() = %t, protected %q, want a mock-up to be neither", env.Workspace.Changed(), env.Session.ProtectedFilesChanged)
			}
		})
	}
}

func TestMockupIsNoTest(t *testing.T) {
	env := toolEnv(t, map[string]string{".muxon/mockups/zorp/app.test.js": "x", ".muxon/mockups/zorp/package.json": "{}"})
	for _, name := range []string{"app.test.js", "package.json", "new.test.js"} {
		if res := runToolArgs(t, NewWrite(), env, map[string]any{"path": ".muxon/mockups/zorp/" + name, "content": "y"}); !res.OK {
			t.Fatalf("write %s = %+v", name, res)
		}
	}
	env.AutoApprove = true
	t.Setenv(helperFilesKey, ".muxon/mockups/zorp/app.test.js .muxon/mockups/zorp/package.json")
	if res := runShell(t, env, map[string]any{"argv": helperArgv(t, "write")}); !res.OK {
		t.Fatalf("shell = %+v", res)
	}
	if s := env.Session; env.Workspace.Changed() || s.ProtectedTestEdit || len(s.ProtectedFilesChanged)+len(s.CandidateTestFiles) > 0 {
		t.Errorf("Changed() = %t, session = %+v", env.Workspace.Changed(), s)
	}
}

func TestMockupsAreProtectedInABenchmark(t *testing.T) {
	env := toolEnv(t, nil)
	env.BenchmarkPolicy = &tools.BenchmarkPolicy{}
	if res := runToolArgs(t, NewWrite(), env, map[string]any{"path": mockupPage, "content": "x"}); res.OK {
		t.Errorf("write = %+v, want .muxon to stay closed", res)
	}
}

// TestWhatCountsAsAChange covers each tool that changes files, inside and outside the
// folder with the mock-ups.
func TestWhatCountsAsAChange(t *testing.T) {
	const style = ".muxon/mockups/zorp/style.css"
	for _, tt := range []struct {
		name  string
		tool  tools.Tool
		args  map[string]any
		mode  string
		files string
		want  bool
	}{
		{name: "write a mock-up", tool: NewWrite(), args: map[string]any{"path": mockupPage, "content": "x"}},
		{name: "write another file", tool: NewWrite(), args: map[string]any{"path": "new.zz", "content": "x"}, want: true},
		{name: "write through a link that leads out", tool: NewWrite(), args: map[string]any{"path": ".muxon/mockups/out/main.zz", "content": "x"}, want: true},
		{name: "replace a link to a file", tool: NewWrite(), args: map[string]any{"path": ".muxon/mockups/main.zz", "content": "x"}},
		{name: "delete a mock-up", tool: NewDelete(), args: map[string]any{"path": style}},
		{name: "delete another file", tool: NewDelete(), args: map[string]any{"path": "src/main.zz"}, want: true},
		{name: "delete through a link that leads out", tool: NewDelete(), args: map[string]any{"path": ".muxon/mockups/out/main.zz"}, want: true},
		{name: "move within the mock-ups", tool: NewDelete(), args: map[string]any{"path": style, "dest": ".muxon/mockups/zorp/look.css"}},
		{name: "move a mock-up into the project", tool: NewDelete(), args: map[string]any{"path": style, "dest": "src/style.css"}, want: true},
		{name: "move a file into the mock-ups", tool: NewDelete(), args: map[string]any{"path": "src/main.zz", "dest": ".muxon/mockups/zorp/main.zz"}, want: true},
		{name: "a command that writes a mock-up", mode: "write", files: mockupPage + " .muxon/mockups/new/logo.svg"},
		{name: "a command that writes another file too", mode: "write", files: mockupPage + " src/main.zz", want: true},
		{name: "a command that writes through a link to a folder", mode: "write", files: ".muxon/mockups/out/main.zz", want: true},
		{name: "a command that writes through a link to a file", mode: "write", files: ".muxon/mockups/main.zz", want: true},
		{name: "a command that removes a mock-up", mode: "remove", files: ".muxon/mockups/zorp"},
		{name: "a command that removes another file", mode: "remove", files: "src/main.zz", want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			before := map[string]string{"src/main.zz": "main", style: "p {}", mockupPage: "<p>zorp"}
			env := toolEnv(t, before)
			root := env.Workspace.Root()
			for target, name := range map[string]string{"../../src": "out", "../../src/main.zz": "main.zz"} {
				if err := os.Symlink(filepath.FromSlash(target), filepath.Join(root, ".muxon", "mockups", name)); err != nil {
					t.Skipf("this system can't make links: %v", err)
				}
			}
			store := checkpoint.New(root, "s")
			env.Checkpoints, env.AutoApprove = store, true
			if tt.mode != "" {
				tt.tool, tt.args = NewShell(), map[string]any{"argv": helperArgv(t, tt.mode)}
				t.Setenv(helperFilesKey, tt.files)
			}
			if res := runToolArgs(t, tt.tool, env, tt.args); !res.OK {
				t.Fatalf("result = %+v", res)
			}
			if got := env.Workspace.Changed(); got != tt.want {
				t.Errorf("Changed() = %t, want %t", got, tt.want)
			}
			if runToolArgs(t, NewFinish(), env, map[string]any{"summary": "done"}); env.Session.PendingVerify != tt.want {
				t.Errorf("finish waits for a check: %t, want %t", env.Session.PendingVerify, tt.want)
			}

			if err := store.Seal(); err != nil {
				t.Fatal(err)
			}
			store.Begin()
			if res := runToolArgs(t, NewCheckpoint(), env, map[string]any{"action": "restore"}); !res.OK {
				t.Fatalf("restore = %+v", res)
			}
			if got := env.Workspace.Changed(); got != tt.want {
				t.Errorf("after undo: Changed() = %t, want %t", got, tt.want)
			}
			for name, want := range before {
				if text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name))); err != nil || string(text) != want {
					t.Errorf("after undo: %s = %q, %v, want %q", name, text, err, want)
				}
			}
		})
	}
}
