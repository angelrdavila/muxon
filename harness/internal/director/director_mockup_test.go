package director

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

const mockupPage = ".muxon/mockups/zorp/index.html"

func checks(got skillResult) int {
	n := 0
	for _, ev := range got.events {
		if ev.Type == "verify.run" {
			n++
		}
	}
	return n
}

// TestOnlyMockupsNeedNoCheck runs goals whose check always fails, so that a goal can only
// be done if the check did not run.
func TestOnlyMockupsNeedNoCheck(t *testing.T) {
	page := map[string]any{"path": mockupPage, "content": "<p>zorp"}
	code := map[string]any{"path": "notes.zz", "content": "zorp"}
	behindLink := map[string]any{"path": ".muxon/mockups/out/notes.zz", "content": "zorp"}
	for protocol, ends := range map[string][]string{"native": {"finish", "text"}, "two_step": {"finish"}} {
		for _, end := range ends {
			for _, tt := range []struct {
				name   string
				writes []map[string]any
				check  bool
			}{
				{"only a mock-up", []map[string]any{page}, false},
				{"a mock-up, then code", []map[string]any{page, code}, true},
				{"code, then a mock-up", []map[string]any{code, page}, true},
				{"through a link that leads out", []map[string]any{page, behindLink}, true},
				{"nothing", nil, false},
			} {
				t.Run(protocol+" "+end+" "+tt.name, func(t *testing.T) {
					t.Setenv("MUXON_HOME", t.TempDir())
					dir := testutil.CopyFixture(t, "go-failing-test")
					if tt.name == "through a link that leads out" {
						if err := os.MkdirAll(filepath.Join(dir, ".muxon", "mockups"), 0o755); err != nil {
							t.Fatal(err)
						}
						if err := os.Symlink(filepath.Join("..", ".."), filepath.Join(dir, ".muxon", "mockups", "out")); err != nil {
							t.Skipf("this system can't make links: %v", err)
						}
					}
					var calls []provider.Response
					for _, args := range tt.writes {
						calls = append(calls, useTool(t, protocol, args["path"].(string), "write", args)...)
					}
					last := []provider.Response{{Text: "There it is."}}
					if end == "finish" {
						last = useTool(t, protocol, "end", "finish", map[string]any{"summary": "there it is"})
					}
					got := skillRun{protocol: protocol, calls: append(calls, last...), edit: func(cfg *Config) {
						cfg.Workspace, cfg.VerifyArgv = dir, []string{"go", "zorp"}
					}}.run(t)
					if checks(got) > 0 != tt.check || got.out.Changed != tt.check {
						t.Errorf("%d checks, Changed %t, want a check %t; outcome %+v, %v", checks(got), got.out.Changed, tt.check, got.out, got.err)
					}
					if tt.check {
						return
					}
					want := map[string]string{"text": "answered", "finish": ReasonOnlyMockups}[end]
					if len(tt.writes) == 0 && end == "finish" {
						want = "no_changes"
					}
					if got.out.State != StateDone || got.out.Reason != want || got.out.ExitCode != 0 || len(got.out.ProtectedFilesChanged) > 0 {
						t.Errorf("outcome = %+v, want done with %s", got.out, want)
					}
				})
			}
		}
	}
}

func TestPreviewInTheDirector(t *testing.T) {
	offered := func(req provider.Request) bool {
		return slices.ContainsFunc(req.Tools, func(d provider.ToolDef) bool { return d.Name == "preview" })
	}
	page := map[string]any{"path": mockupPage, "content": "<p>zorp"}
	for _, tt := range []struct {
		name    string
		edit    func(*Config)
		offered bool
		want    string
	}{
		{"with a user", func(cfg *Config) {
			cfg.ShowPreview = func(_ context.Context, path string) (string, error) { return "http://zorp.test/" + path, nil }
		}, true, "http://zorp.test/" + mockupPage},
		{"that can't be shown", func(cfg *Config) {
			cfg.ShowPreview = func(context.Context, string) (string, error) { return "", errors.New("no port is free") }
		}, true, "no port is free"},
		{"headless", func(cfg *Config) { cfg.Interactive = false }, true, "No user is here to look at it. Name this file at the end, so that they can open it: " + mockupPage},
		{"in an eval", func(cfg *Config) { cfg.Interactive, cfg.DisablePreview = false, true }, false, "unknown tool"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			calls := useTool(t, "native", "1", "write", page)
			calls = append(calls, useTool(t, "native", "2", "preview", map[string]any{"path": mockupPage})...)
			calls = append(calls, useTool(t, "native", "3", "finish", map[string]any{"summary": "it is in " + mockupPage})...)
			got := skillRun{protocol: "native", calls: calls, edit: tt.edit}.run(t)
			if got.err != nil || got.out.State != StateDone || got.out.Reason != ReasonOnlyMockups {
				t.Fatalf("outcome = %+v, %v", got.out, got.err)
			}
			if offered(got.requests[0]) != tt.offered {
				t.Errorf("preview offered: %t, want %t", !tt.offered, tt.offered)
			}
			if text := got.last(t); !strings.Contains(text, tt.want) {
				t.Errorf("the model did not read %q:\n%s", tt.want, text)
			}
			if strings.Contains(got.trace, "zorp.test") {
				t.Errorf("the trace has the address:\n%s", got.trace)
			}
		})
	}
}

func TestMockupInThePromptStaysTheSameForAGoal(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	calls := useTool(t, "native", "1", "write", map[string]any{"path": mockupPage, "content": "<p>zorp"})
	calls = append(calls, provider.Response{Text: "Done."})
	got := skillRun{protocol: "native", calls: calls, edit: func(cfg *Config) { cfg.Mockup = mockupPage }}.run(t)
	for i, req := range got.requests {
		if system := req.Messages[0].Content; system != got.requests[0].Messages[0].Content || strings.Count(system, "The user is looking at your mock-up "+mockupPage+". If they want a change to it, load the skill mockup, ") != 1 {
			t.Errorf("request %d:\n%s", i, system)
		}
	}
}
