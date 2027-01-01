package director

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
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
						cfg.Workspace, cfg.VerifyArgv, cfg.DisablePreview = dir, []string{"go", "zorp"}, true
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
			testutil.HomeWithoutBrowser(t)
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

// TestGoalEndsAfterTheReviewOfItsMockup lets a model end its goal too early.
func TestGoalEndsAfterTheReviewOfItsMockup(t *testing.T) {
	write := map[string]any{"path": mockupPage, "content": "<p>zorp"}
	for _, tt := range []struct {
		name string
		// looks is whether the model calls preview, and browser whether muxon has one.
		looks, browser bool
		rounds         int
		// asks is what the model reads when it ends, if the goal goes on.
		asks string
	}{
		{"without a look", false, false, 0, "you did not look at .muxon/mockups/zorp"},
		{"after the first look", true, true, 0, "three worst faults, as someone"},
		{"without a browser", true, false, 0, ""},
		{"with hardly any rounds left", false, false, 4, ""},
	} {
		for protocol, ends := range map[string][]string{"native": {"finish", "text"}, "two_step": {"finish"}} {
			for _, end := range ends {
				t.Run(tt.name+" "+protocol+" "+end, func(t *testing.T) {
					if tt.browser {
						testutil.NeedBrowser(t, browser.Find)
						t.Setenv("MUXON_HOME", t.TempDir())
					} else {
						testutil.HomeWithoutBrowser(t)
					}
					ending := func(id string) []provider.Response {
						if end == "text" {
							return []provider.Response{{Text: "There it is."}}
						}
						return useTool(t, protocol, id, "finish", map[string]any{"summary": "there it is"})
					}
					calls := useTool(t, protocol, "1", "write", write)
					if tt.looks {
						calls = append(calls, useTool(t, protocol, "2", "preview", map[string]any{"path": mockupPage})...)
					}
					calls = append(calls, ending("3")...)
					if tt.asks != "" {
						calls = append(calls, ending("4")...)
					}
					got := skillRun{protocol: protocol, calls: calls, edit: func(cfg *Config) { cfg.MaxRounds = tt.rounds }}.run(t)
					if got.err != nil || got.out.State != StateDone {
						t.Fatalf("outcome = %+v, %v", got.out, got.err)
					}
					text := historyText(got.out.History)
					if asked := strings.Count(text, "Not done yet: "); asked > 1 || (asked == 1) != (tt.asks != "") || !strings.Contains(text, tt.asks) {
						t.Errorf("the model was kept %d times, want %q:\n%s", asked, tt.asks, text)
					}
				})
			}
		}
	}
}

func TestMockupInThePromptStaysTheSameForAGoal(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	calls := useTool(t, "native", "1", "write", map[string]any{"path": mockupPage, "content": "<p>zorp"})
	calls = append(calls, provider.Response{Text: "Done."}, provider.Response{Text: "Done."})
	got := skillRun{protocol: "native", calls: calls, edit: func(cfg *Config) { cfg.Mockup = mockupPage }}.run(t)
	for i, req := range got.requests {
		if system := req.Messages[0].Content; system != got.requests[0].Messages[0].Content || strings.Count(system, "The user is looking at your mock-up "+mockupPage+". If they want a change to it, load the skill mockup, ") != 1 {
			t.Errorf("request %d:\n%s", i, system)
		}
	}
}

// TestPreviewAddressStaysOutOfTheTraceAndTheLog lets the model read the page that it
// showed, whose address has a secret part.
func TestPreviewAddressStaysOutOfTheTraceAndTheLog(t *testing.T) {
	testutil.HomeWithoutBrowser(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, filepath.Dir(mockupPage)), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, mockupPage), []byte("<title>Zorp</title><p>Zorp it."), 0o600); err != nil {
		t.Fatal(err)
	}
	server := preview.New(dir, nil)
	defer server.Close()
	address, err := server.Open(mockupPage)
	if err != nil {
		t.Fatal(err)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	site, secret := "http://"+parsed.Host, strings.Trim(parsed.Path, "/")

	calls := useTool(t, "native", "1", "preview", map[string]any{"path": mockupPage})
	for i, target := range []string{address, address + "files/index.html", address + "files/none.html"} {
		calls = append(calls, useTool(t, "native", fmt.Sprint(i+2), "fetch", map[string]any{"url": target})...)
	}
	calls = append(calls, provider.Response{Text: "The page is at " + address + "."})
	var asked []string
	got := skillRun{protocol: "native", calls: calls, edit: func(cfg *Config) {
		cfg.Workspace, cfg.Approvals = dir, tools.NewApprovals(false)
		cfg.ShowPreview = func(_ context.Context, path string) (string, error) { return server.Open(path) }
		cfg.AskSite = func(_ context.Context, req tools.SiteRequest) (tools.Answer, error) {
			asked = append(asked, req.Address.Site())
			return tools.Answer{Decision: tools.AllowSession}, nil
		}
	}}.run(t)

	if got.err != nil || got.out.Reason != "answered" || len(asked) > 0 {
		t.Errorf("outcome = %+v, %v; asked about %v, want no question about a page of muxon", got.out, got.err, asked)
	}
	if text := historyText(got.out.History); !strings.Contains(text, "Zorp it.") || !strings.Contains(text, "HTTP 404") {
		t.Errorf("the model did not read the page and the missing one:\n%s", text)
	}
	if strings.Contains(got.trace, secret) {
		t.Errorf("the trace has the address:\n%s", got.trace)
	}
	logs := chatLogs(t)
	if len(logs) != 1 || logs[0].source != "fetch" || !strings.Contains(logs[0].errText, site) || !strings.Contains(logs[0].errText, "HTTP 404") {
		t.Errorf("logs = %+v, want the missing page with its site", logs)
	}
	for _, log := range logs {
		if strings.Contains(log.message+log.errText, secret) {
			t.Errorf("the log has the address: %+v", log)
		}
	}
}

func TestFailedCallLogsOnlySitesOfAddresses(t *testing.T) {
	got := toolFailureText(errors.New("no tool calls in response"), provider.Response{Text: "See http://127.0.0.1:4000/ZORP/."})
	if want := "no tool calls in response\nmodel text: See http://127.0.0.1:4000."; got != want {
		t.Errorf("toolFailureText() = %q, want %q", got, want)
	}
}
