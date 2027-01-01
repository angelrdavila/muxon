package director

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// followUp is what a [follower] does after it read the last result.
type followUp func(last string) (tool string, args map[string]any)

// follower is a model that decides by what the last tool returned.
type follower struct {
	*testing.T
	protocol string
	steps    []followUp
	args     string
}

func (f *follower) Complete(_ context.Context, req provider.Request) (provider.Response, error) {
	if f.args != "" {
		args := f.args
		f.args = ""
		return provider.Response{Text: args}, nil
	}
	if len(f.steps) == 0 {
		return provider.Response{Text: "Done."}, nil
	}
	last := ""
	for _, msg := range req.Messages {
		if msg.Role == "tool" {
			last = msg.Content
		}
	}
	tool, args := f.steps[0](last)
	f.steps = f.steps[1:]
	raw, err := json.Marshal(args)
	if err != nil {
		f.Fatal(err)
	}
	if f.protocol == "two_step" {
		f.args = string(raw)
		return provider.Response{Text: `{"tool":"` + tool + `"}`}, nil
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: "1", Name: tool, Arguments: raw}}, FinishReason: "tool_calls"}, nil
}

func (f *follower) Stream(context.Context, provider.Request) (provider.Stream, error) {
	f.Fatal("not streamed")
	return nil, nil
}

func newBrowser(t *testing.T) *browser.Browser {
	t.Helper()
	b := browser.New(browser.Options{})
	t.Cleanup(func() {
		if err := b.Close(); err != nil {
			t.Error(err)
		}
	})
	return b
}

// webGoal is a goal in which the model may use b. It returns what the browser returned.
type webGoal struct {
	Outcome
	outputs []string
	sites   []tools.SiteRequest
	command []tools.CommandRequest
}

func runWeb(t *testing.T, dir string, b *browser.Browser, script []provider.Response, edit func(*Config)) *webGoal {
	t.Helper()
	goal := &webGoal{}
	goal.Outcome = runIn(t, dir, script, func(cfg *Config) {
		cfg.Interactive, cfg.Browser = true, b
		cfg.AskSite = func(_ context.Context, req tools.SiteRequest) (tools.Answer, error) {
			goal.sites = append(goal.sites, req)
			return tools.Answer{Decision: tools.AllowOnce}, nil
		}
		cfg.AskCommand = func(_ context.Context, req tools.CommandRequest) (tools.Answer, error) {
			goal.command = append(goal.command, req)
			return tools.Answer{Decision: tools.AllowOnce}, nil
		}
		cfg.OnTool = func(act ToolActivity) {
			if act.Done {
				goal.outputs = append(goal.outputs, act.Output)
			}
		}
		if edit != nil {
			edit(cfg)
		}
	})
	return goal
}

func browserCall(t *testing.T, args map[string]any) provider.Response {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: "b", Name: "browser", Arguments: raw}}, FinishReason: "tool_calls"}
}

func serveText(t *testing.T, html string) string {
	t.Helper()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, html)
	}))
	t.Cleanup(server.Close)
	return server.URL
}

// TestModelFixesWhatThePageReports starts a server, finds an error in the console of its
// page, fixes the file and looks again.
func TestModelFixesWhatThePageReports(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	for _, protocol := range []string{"native", "two_step"} {
		t.Run(protocol, func(t *testing.T) {
			dir := t.TempDir()
			for name, text := range map[string]string{
				"index.html": `<title>Cart</title><p id="total">Loading</p><button id="more">More</button><script src="cart.js"></script>`,
				"cart.js":    "let n = 6;\nconst show = () => { document.getElementById('totl').textContent = 'Total ' + n; };\ndocument.getElementById('more').onclick = () => { n++; show(); };\nshow();\n",
			} {
				if err := os.WriteFile(filepath.Join(dir, name), []byte(text), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			address := ""
			open := func(string) (string, map[string]any) {
				return "browser", map[string]any{"action": "open", "url": address}
			}
			saw := func(last string, wanted ...string) {
				t.Helper()
				for _, want := range wanted {
					if !strings.Contains(last, want) {
						t.Errorf("the model did not see %q:\n%s", want, last)
					}
				}
			}
			model := &follower{T: t, protocol: protocol, steps: []followUp{
				func(string) (string, map[string]any) {
					return "process", map[string]any{"action": "start", "name": "web", "argv": testutil.Program(t, "share=.", "wait")}
				},
				func(last string) (string, map[string]any) {
					address = regexp.MustCompile(`http://\S+`).FindString(last)
					return open(last)
				},
				func(last string) (string, map[string]any) {
					saw(last, `Page: "Cart"`, `text "Loading"`, "Errors since the last call:", "Cannot set properties of null", "cart.js:2")
					return "read", map[string]any{"path": "cart.js", "start_line": 1, "end_line": 4}
				},
				func(string) (string, map[string]any) {
					return "patch", map[string]any{"path": "cart.js", "format": "search_replace", "replacements": []map[string]string{{"search": "'totl'", "replace": "'total'"}}}
				},
				open,
				func(last string) (string, map[string]any) {
					saw(last, `text "Total 6"`)
					if strings.Contains(last, "Errors since") {
						t.Errorf("the page still has errors:\n%s", last)
					}
					return "browser", map[string]any{"action": "click", "ref": testutil.Ref(last, `button "More"`)}
				},
				func(last string) (string, map[string]any) {
					saw(last, `Clicked button "More"`, `text "Total 7"`)
					return "finish", map[string]any{"summary": "fixed the total"}
				},
			}}
			goal := runWeb(t, dir, newBrowser(t), nil, func(cfg *Config) {
				cfg.Provider, cfg.DisableEscalation = model, true
				worker, err := cfg.Manifest.ResolveRole("worker")
				if err != nil {
					t.Fatal(err)
				}
				worker.Capabilities.ToolProtocol = protocol
			})
			if len(model.steps) > 0 {
				t.Errorf("%d steps were not reached", len(model.steps))
			}
			if goal.State != StateDone || goal.Reason != "unverified" {
				t.Errorf("the goal ended as %s %s; using the page is no verification", goal.State, goal.Reason)
			}
			if len(goal.sites) != 1 || len(goal.command) != 1 || goal.sites[0].WebContent {
				t.Errorf("asked about sites %+v and commands %+v, want one each", goal.sites, goal.command)
			}
		})
	}
}

// TestPageAfterTheServerWasPaused opens a page before a check, which pauses its server and
// starts it again, and uses it afterwards.
func TestPageAfterTheServerWasPaused(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(`<h1>Shop</h1><a href="cart.html">Cart</a>`), 0o600); err != nil {
		t.Fatal(err)
	}
	free, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	at := free.Addr().String()
	_ = free.Close()
	open := map[string]any{"action": "open", "url": "http://" + at}
	expect := func(last, want string) {
		t.Helper()
		if !strings.Contains(last, want) {
			t.Errorf("the model did not see %q:\n%s", want, last)
		}
	}
	const advice = "Check its server: it may have stopped, be still starting or have a new address."
	model := &follower{T: t, steps: []followUp{
		func(string) (string, map[string]any) {
			return "process", map[string]any{"action": "start", "name": "web", "argv": testutil.Program(t, "sleep=4s", "at="+at, "share=.", "wait")}
		},
		func(string) (string, map[string]any) { return "browser", open },
		func(last string) (string, map[string]any) {
			expect(last, `heading "Shop"`)
			return "write", map[string]any{"path": "cart.html", "content": "<h1>Cart</h1>"}
		},
		func(string) (string, map[string]any) { return "finish", map[string]any{"summary": "added the cart"} },
		func(string) (string, map[string]any) { return "browser", map[string]any{"action": "read"} },
		func(last string) (string, map[string]any) {
			expect(last, `heading "Shop"`)
			return "browser", map[string]any{"action": "click", "ref": testutil.Ref(last, `link "Cart"`)}
		},
		func(last string) (string, map[string]any) {
			expect(last, "Page: ")
			expect(last, at+"/cart.html")
			expect(last, advice)
			return "browser", open
		},
		func(last string) (string, map[string]any) {
			expect(last, advice)
			return "process", map[string]any{"action": "read", "name": "web", "wait_seconds": 6}
		},
		func(last string) (string, map[string]any) {
			expect(last, "web is running")
			return "browser", open
		},
		func(last string) (string, map[string]any) {
			expect(last, `heading "Shop"`)
			if strings.Contains(last, "Errors since") {
				t.Errorf("the page still has the errors of the call before:\n%s", last)
			}
			return "browser", map[string]any{"action": "click", "ref": testutil.Ref(last, `link "Cart"`)}
		},
	}}
	goal := runWeb(t, dir, newBrowser(t), nil, func(cfg *Config) {
		cfg.Provider, cfg.DisableEscalation, cfg.MaxRounds = model, true, 20
		cfg.VerifyArgv = testutil.Program(t, "say=the cart is empty", "exit=1")
	})
	if len(model.steps) > 0 || len(goal.outputs) == 0 {
		t.Fatalf("%d steps were not reached: %+v", len(model.steps), goal.Outcome)
	}
	expect(goal.outputs[len(goal.outputs)-1], `heading "Cart"`)
}

// TestModelUsesItsOwnMockup lets the model try the page that it showed. The address has a
// secret part, which only the conversation may have.
func TestModelUsesItsOwnMockup(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	t.Setenv("MUXON_HOME", t.TempDir())
	var logged bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logged, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })

	dir, trace, address, elsewhere := t.TempDir(), filepath.Join(t.TempDir(), "trace.jsonl"), "", serveText(t, "<h1>Other</h1>")
	server := preview.New(dir, nil)
	t.Cleanup(func() { _ = server.Close() })
	use := func(args map[string]any) (string, map[string]any) { return "browser", args }
	expect := func(last string, wanted ...string) {
		t.Helper()
		for _, want := range wanted {
			if !strings.Contains(last, want) {
				t.Errorf("the model did not see %q:\n%s", want, last)
			}
		}
	}
	model := &follower{T: t, steps: []followUp{
		func(string) (string, map[string]any) {
			return "write", map[string]any{"path": mockupPage, "content": `<h1>Settings</h1><input id="who" aria-label="Name"><button onclick="log.textContent = 'Saved ' + who.value">Save</button><p id="log"></p>`}
		},
		func(string) (string, map[string]any) { return "preview", map[string]any{"path": mockupPage} },
		func(last string) (string, map[string]any) {
			address = regexp.MustCompile(`http://\S+`).FindString(last)
			return use(map[string]any{"action": "open", "url": address})
		},
		func(last string) (string, map[string]any) {
			expect(last, `heading "Settings"`)
			return use(map[string]any{"action": "type", "ref": testutil.Ref(last, `textbox "Name"`), "text": "Ada"})
		},
		func(last string) (string, map[string]any) {
			expect(last, `value "Ada"`)
			return use(map[string]any{"action": "click", "ref": testutil.Ref(last, `button "Save"`)})
		},
		func(last string) (string, map[string]any) {
			expect(last, `text "Saved Ada"`)
			if strings.Contains(last, "Note:") || strings.Contains(last, "Errors since") {
				t.Errorf("the page has a problem:\n%s", last)
			}
			return "patch", map[string]any{"path": mockupPage, "format": "search_replace", "replacements": []map[string]string{{"search": "<h1>Settings</h1>", "replace": "<h1>All settings</h1>"}}}
		},
		func(string) (string, map[string]any) {
			return use(map[string]any{"action": "wait", "text": "All settings"})
		},
		func(last string) (string, map[string]any) {
			expect(last, `heading "All settings"`)
			return use(map[string]any{"action": "click", "ref": "e999"})
		},
		func(last string) (string, map[string]any) {
			expect(last, "e999", address)
			return use(map[string]any{"action": "open", "url": elsewhere})
		},
	}}
	goal := runWeb(t, dir, newBrowser(t), nil, func(cfg *Config) {
		cfg.Provider, cfg.DisableEscalation, cfg.MaxRounds, cfg.TracePath = model, true, 20, trace
		cfg.ShowPreview = func(_ context.Context, path string) (string, error) { return server.Open(path) }
	})
	if len(model.steps) > 0 || goal.Reason != "answered" {
		t.Fatalf("%d steps were not reached: %+v", len(model.steps), goal.Outcome)
	}
	if len(goal.sites) != 1 || goal.sites[0].WebContent || !strings.HasPrefix(elsewhere, goal.sites[0].Address.Site()) {
		t.Errorf("asked about %+v, want only the other site, and nothing from the web", goal.sites)
	}
	parsed, err := url.Parse(address)
	if err != nil {
		t.Fatal(err)
	}
	secret := strings.Trim(parsed.Path, "/")
	written, err := os.ReadFile(trace)
	if err != nil {
		t.Fatal(err)
	}
	logs := chatLogs(t)
	if len(logs) != 1 || !strings.Contains(logs[0].errText, "http://"+parsed.Host) {
		t.Errorf("logs = %+v, want the failed click with its site", logs)
	}
	if text := string(written) + logged.String() + fmt.Sprint(logs); len(secret) < 20 || strings.Contains(text, secret) {
		t.Errorf("the secret part %q is in the trace or a log:\n%s", secret, text)
	}
}

func TestBrowserIsOfferedLikeSites(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name string
		edit func(*Config)
		want bool
	}{
		{"interactive", func(*Config) {}, true},
		{"no browser given", func(cfg *Config) { cfg.Browser = nil }, true},
		{"read-only", func(cfg *Config) { cfg.Permission = "read-only" }, false},
		{"headless", func(cfg *Config) { cfg.Interactive = false }, false},
		{"headless yolo", func(cfg *Config) { cfg.Interactive, cfg.Permission, cfg.AutoApprove = false, "full", true }, true},
		{"benchmark", func(cfg *Config) { cfg.Browser, cfg.BenchmarkPolicy = nil, &tools.BenchmarkPolicy{} }, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			goal := runWeb(t, t.TempDir(), newBrowser(t), []provider.Response{browserCall(t, map[string]any{"action": "read"}), finishCall("f", `{"summary":"done"}`)}, tt.edit)
			if got := strings.Contains(goal.outputs[0], "no page is open"); got != tt.want || got == strings.Contains(goal.outputs[0], "unknown tool") {
				t.Errorf("output %q, want the tool offered: %t", goal.outputs[0], tt.want)
			}
		})
	}
}

func TestGoalEndsItsOwnBrowser(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	_, left := testutil.TempFolder(t)
	page := testutil.NewLivePage(t, "<h1>Hello</h1>")
	goal := runWeb(t, t.TempDir(), nil, []provider.Response{
		browserCall(t, map[string]any{"action": "open", "url": page.URL}), {Text: "Done."},
	}, nil)
	if !strings.Contains(goal.outputs[0], `heading "Hello"`) {
		t.Errorf("open: %s", goal.outputs[0])
	}
	if page.Shown() || len(left()) > 0 {
		t.Errorf("after the goal the page is still shown, or files are left: %v", left())
	}
}

// elsewhere returns the address of a local page on a site that counts as one of another
// computer, because only a browser with the settings of [findElsewhere] finds it here.
func elsewhere(url, name string) string {
	return strings.Replace(url, "127.0.0.1", name+".elsewhere.test", 1)
}

func findElsewhere(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	settings := "[browser]\nargs = [\"--host-resolver-rules=MAP *.elsewhere.test 127.0.0.1\"]\n"
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte(settings), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestHeadlessBrowserStopsAfterWebContent(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	other := serveText(t, "Other")
	home := serveText(t, `<a href="`+elsewhere(other, "two")+`">Leave</a>`)
	goal := runWeb(t, t.TempDir(), newBrowser(t), []provider.Response{
		browserCall(t, map[string]any{"action": "open", "url": elsewhere(home, "one")}),
		browserCall(t, map[string]any{"action": "click", "ref": "e1"}),
		shellCall(t, "s", "go", "version"),
		finishCall("f", `{"summary":"done"}`),
	}, func(cfg *Config) {
		findElsewhere(t)
		cfg.Interactive, cfg.Permission, cfg.AutoApprove, cfg.AskSite, cfg.AskCommand = false, "full", true, nil, nil
	})
	for i, want := range []string{`link "Leave" [e1]`, "opening " + elsewhere(other, "two") + " needs the user's approval, and no user is present", "no user is present"} {
		if !strings.Contains(goal.outputs[i], want) {
			t.Errorf("call %d returned %q, want %q", i, goal.outputs[i], want)
		}
	}
}

func TestOpenPageTaintsTheNextGoal(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	b, url := newBrowser(t), serveText(t, "Hello")
	for name, outside := range map[string]bool{"local": false, "outside": true} {
		t.Run(name, func(t *testing.T) {
			auto := tools.NewApprovals(true)
			auto.SetAuto(true)
			edit := func(cfg *Config) {
				findElsewhere(t)
				cfg.Approvals = auto
			}
			address, want := url, 0
			if outside {
				address, want = elsewhere(url, "one"), 1
			}
			runWeb(t, t.TempDir(), b, []provider.Response{browserCall(t, map[string]any{"action": "open", "url": address}), {Text: "Open."}}, edit)
			goal := runWeb(t, t.TempDir(), b, []provider.Response{
				shellCall(t, "1", "go", "version"), browserCall(t, map[string]any{"action": "read"}), shellCall(t, "2", "go", "env", "GOOS"), {Text: "Read."},
			}, edit)
			if !strings.Contains(goal.outputs[1], "Hello") || len(goal.command) != want || want == 1 && (!goal.command[0].WebContent || goal.command[0].Argv[1] != "env") {
				t.Errorf("the page %q; asked about %+v, want %d questions, only after the page was read", goal.outputs[1], goal.command, want)
			}
		})
	}
}

func TestBrowserAndLoops(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, browser.Find)
	url := serveText(t, `<p id="n">0</p><button onclick="n.textContent++">More</button><button>Dead</button>`)
	open := browserCall(t, map[string]any{"action": "open", "url": url})
	click := func(ref string) provider.Response {
		return browserCall(t, map[string]any{"action": "click", "ref": ref})
	}
	read := browserCall(t, map[string]any{"action": "read"})
	for _, tt := range []struct {
		name  string
		calls []provider.Response
		loop  bool
	}{
		{"reading", []provider.Response{open, read, read, read, read}, false},
		{"clicks that change the page", []provider.Response{open, click("e1"), click("e1"), click("e1"), click("e1")}, false},
		{"starting over", []provider.Response{open, click("e1"), open, click("e3"), open, click("e5"), open}, false},
		{"clicks that change nothing", []provider.Response{open, click("e2"), click("e2"), click("e2"), click("e2"), click("e2")}, true},
		{"failing", []provider.Response{open, click("e99"), click("e99"), click("e99"), click("e99")}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			goal := runWeb(t, t.TempDir(), newBrowser(t), append(slices.Clone(tt.calls), provider.Response{Text: "Done."}), nil)
			found := slices.ContainsFunc(goal.History, func(msg provider.Message) bool { return strings.Contains(msg.Content, "without progress") })
			if found != tt.loop {
				t.Errorf("a loop was found: %t, want %t\n%s", found, tt.loop, strings.Join(goal.outputs, "\n"))
			}
		})
	}
}
