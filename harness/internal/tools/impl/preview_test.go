package impl

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

const mockupPage = ".muxon/mockups/zorp/index.html"

func TestPreviewShowsAPageToTheUser(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, map[string]string{"docs/zorp.html": "<p>zorp", "docs/other.html": "<p>other"})
	var shown []string
	env.ShowPreview = func(_ context.Context, path string) (string, error) {
		if path != "docs/zorp.html" {
			return "", errors.New("no port is free")
		}
		shown = append(shown, path)
		return "http://127.0.0.1:1/zorp/", nil
	}
	res := runTool(t, NewPreview(noBrowser), env, `{"path":"docs/zorp.html"}`)
	for _, want := range []string{"http://127.0.0.1:1/zorp/", "loads again by itself", "nothing from the internet", "no storage", "could not look at the page", "no zorp here"} {
		if !res.OK || !strings.Contains(res.Text, want) {
			t.Errorf("result = %+v, want %q in it", res, want)
		}
	}
	if len(shown) != 1 {
		t.Errorf("shown = %q", shown)
	}
	for _, args := range []string{`{"path":"gone.html"}`, `{"path":"docs/other.html"}`, `{}`, `{"path":3}`} {
		if res := runTool(t, NewPreview(noBrowser), env, args); res.OK {
			t.Errorf("preview %s = %+v, want a failure", args, res)
		}
	}
}

func TestPreviewWithoutAUserNamesThePath(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, map[string]string{
		"docs/index.html": "<p>zorp", "docs/zorp.md": "# Zorp", "notes.txt": "zorp", "zorp.zorp": "\x00\x01", ".env": "<html>", mockupPage: "<p>zorp",
	})
	var kept []string
	env.KeepShown = func(_ context.Context, path string) error {
		kept = append(kept, path)
		return errors.New("no zorp left")
	}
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
		{"notes.txt", "notes.txt", true},
		{"zorp.zorp", "open it in another program", true},
		{".env", "", false},
		{"", "", false},
	} {
		res := runToolArgs(t, NewPreview(noBrowser), env, map[string]any{"path": tt.path})
		if res.OK != tt.ok || !strings.Contains(res.Text, tt.want) || strings.Contains(res.Text, "http") {
			t.Errorf("preview %q = %+v, want ok %t with %q and no address", tt.path, res, tt.ok, tt.want)
		}
		if strings.Contains(res.Text, env.Workspace.Root()) {
			t.Errorf("preview %q names the folder of the user:\n%s", tt.path, res.Text)
		}
	}
	if want := []string{"docs/index.html", "docs/index.html", mockupPage, "docs/zorp.md", "notes.txt", "zorp.zorp"}; !slices.Equal(kept, want) {
		t.Errorf("kept = %q, want %q", kept, want)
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
	t.Parallel()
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

// noBrowser is how a browser starts on a computer that has none.
func noBrowser() (browser.Options, error) { return browser.Options{}, errors.New("no zorp here") }

func installedBrowser() (browser.Options, error) { return browser.Options{}, nil }

func TestPreviewTellsWhatThePageLooksLike(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	env := toolEnv(t, map[string]string{
		"docs/zorp.html": `<!doctype html><title>Zorp</title><body style="margin:0"><img src="gone.png"><img src="/outside.png"><script>console.error('zorp failed')</script>
<div class="zorp" style="width:500px;height:1000px;background:#eee">Zorp</div>`,
		"docs/zorp.md": "# Zorp",
	})
	var saved int
	env.SavePicture = func([]byte) (string, error) {
		saved++
		return fmt.Sprintf("pictures/%d.png", saved), nil
	}
	res := runTool(t, NewPreview(installedBrowser), env, `{"path":"docs/zorp.html"}`)
	for _, want := range []string{
		"In a window 1280 pixels wide:\n  Picture 1 shows the whole page.\n  No text is cut off",
		"In a window 360 pixels wide:\n  Picture 2 shows", "The page scrolls sideways: it is 500 pixels wide in a window of 360", `<div class="zorp">`,
		"Errors of the page:", `"zorp failed"`, "GET gone.png failed", "GET /outside.png failed",
	} {
		if !res.OK || !strings.Contains(res.Text, want) {
			t.Errorf("the result has not %q:\n%s", want, res.Text)
		}
	}
	if strings.Contains(res.Text, "127.0.0.1") || strings.Contains(res.Text, "This was look") {
		t.Errorf("the result has an address that is gone, or asks for a review of a page that is no mock-up:\n%s", res.Text)
	}
	if len(res.Images) != 2 || res.Images[0].Width != 1280 || res.Images[0].Height < 1000 || res.Images[1].Width != 360 {
		t.Errorf("pictures = %+v", res.Images)
	}
	if res := runTool(t, NewPreview(installedBrowser), env, `{"path":"docs/zorp.md"}`); !res.OK || len(res.Images) > 0 || strings.Contains(res.Text, "window") {
		t.Errorf("a Markdown file = %+v, want no look at it", res)
	}
}

func TestPreviewAsksForAReviewOfAMockup(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	env := toolEnv(t, map[string]string{mockupPage: "<p>zorp"})
	look := func() string {
		t.Helper()
		res := runToolArgs(t, NewPreview(installedBrowser), env, map[string]any{"path": mockupPage})
		if !res.OK {
			t.Fatalf("preview = %+v", res)
		}
		return res.Text
	}
	if got := look(); strings.Contains(got, "This was look") {
		t.Errorf("a mock-up that the goal did not change needs no review:\n%s", got)
	}
	for i, want := range []string{"look 1 of 3", "look 2 of 3", "look 3 of 3", "look 4 of 4"} {
		if res := runToolArgs(t, NewWrite(), env, map[string]any{"path": mockupPage, "content": fmt.Sprintf("<p>zorp %d", i)}); !res.OK {
			t.Fatal(res.Text)
		}
		if got := look(); !strings.Contains(got, want) || strings.Contains(got, "three worst faults") != (i == 0) || strings.Contains(got, "Fix only what is broken") != (i >= 2) {
			t.Errorf("look %d:\n%s", i+1, got)
		}
	}
}

// TestPreviewKnowsWhatAPageIsMadeOf changes only a script that a style and a page away from it
// load.
func TestPreviewKnowsWhatAPageIsMadeOf(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	const script = ".muxon/mockups/zorp.js"
	env := toolEnv(t, map[string]string{
		".muxon/mockups/zorp.html": `<!doctype html><link rel="stylesheet" href="zorp.css"><p>zorp</p><script src="zorp.js"></script>`,
		".muxon/mockups/zorp.css":  "p { margin: 0 }",
		script:                     "",
	})
	for i, want := range []string{"look 1 of 3", "look 2 of 3"} {
		if res := runToolArgs(t, NewWrite(), env, map[string]any{"path": script, "content": fmt.Sprintf("const zorp = %d", i)}); !res.OK {
			t.Fatal(res.Text)
		}
		if res := runToolArgs(t, NewPreview(installedBrowser), env, map[string]any{"path": ".muxon/mockups/zorp.html"}); !strings.Contains(res.Text, want) {
			t.Errorf("the look has not %q:\n%s", want, res.Text)
		}
	}
	if got := env.MissingReview(); got != "" {
		t.Errorf("missing = %q after two looks at the page", got)
	}
}

// TestPreviewNeedsNoApproval lets the model open the page that muxon shows, and no other one.
func TestPreviewNeedsNoApproval(t *testing.T) {
	t.Parallel()
	env := toolEnv(t, map[string]string{"zorp.html": "<p>zorp"})
	env.Approvals, env.Session.Tainted = tools.NewApprovals(false), true
	env.ShowPreview = func(context.Context, string) (string, error) { return "http://127.0.0.1:4000/ZORP/", nil }
	allowed := func(raw string) bool {
		address, err := security.ParseAddress(raw)
		if err != nil {
			t.Fatal(err)
		}
		return env.ApproveSite(t.Context(), address) == nil
	}
	if allowed("http://127.0.0.1:4000/ZORP/") {
		t.Error("the site was open before muxon showed a page there")
	}
	if res := runTool(t, NewPreview(noBrowser), env, `{"path":"zorp.html"}`); !res.OK {
		t.Fatal(res.Text)
	}
	if !allowed("http://127.0.0.1:4000/ZORP/files/zorp.html") {
		t.Error("the page of muxon needs an approval")
	}
	if allowed("http://127.0.0.1:4001/") || allowed("http://localhost:4000/") {
		t.Error("another site needs no approval")
	}
}
