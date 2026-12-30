package director

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

func TestCommandsAndSitesOffered(t *testing.T) {
	askCommand := func(context.Context, tools.CommandRequest) (tools.Answer, error) { return tools.Answer{}, nil }
	askSite := func(context.Context, tools.SiteRequest) (tools.Answer, error) { return tools.Answer{}, nil }
	tests := []struct {
		name            string
		cfg             Config
		commands, sites bool
	}{
		{"interactive edit asks", Config{Interactive: true, AskCommand: askCommand, AskSite: askSite}, true, true},
		{"interactive edit can only ask about commands", Config{Interactive: true, AskCommand: askCommand}, true, false},
		{"interactive edit can only ask about sites", Config{Interactive: true, AskSite: askSite}, false, true},
		{"interactive read-only", Config{Interactive: true, AskCommand: askCommand, AskSite: askSite, Permission: "read-only"}, false, false},
		{"interactive full", Config{Interactive: true, Permission: "full"}, true, true},
		{"headless edit", Config{Permission: "edit", AutoApprove: true}, false, false},
		{"headless full", Config{Permission: "full"}, false, false},
		{"headless yolo", Config{Permission: "full", AutoApprove: true}, true, true},
		{"benchmark", Config{Permission: "full", AutoApprove: true, BenchmarkPolicy: &tools.BenchmarkPolicy{}}, false, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := commandsOffered(tt.cfg); got != tt.commands {
				t.Errorf("commandsOffered() = %t, want %t", got, tt.commands)
			}
			if got := sitesOffered(tt.cfg); got != tt.sites {
				t.Errorf("sitesOffered() = %t, want %t", got, tt.sites)
			}
		})
	}
}

func TestFetchInAGoal(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, "<title>Zorp</title><p>The answer is 42.")
	}))
	defer server.Close()
	args, err := json.Marshal(map[string]string{"url": server.URL})
	if err != nil {
		t.Fatal(err)
	}
	for _, tt := range []struct {
		name  string
		edit  func(*Config)
		asked int
		want  string
	}{
		{"interactive", func(cfg *Config) { cfg.Interactive = true }, 1, "The answer is 42."},
		{"interactive read-only", func(cfg *Config) { cfg.Interactive, cfg.Permission = true, "read-only" }, 0, `unknown tool "fetch"`},
		{"headless", func(*Config) {}, 0, `unknown tool "fetch"`},
		{"headless yolo", func(cfg *Config) { cfg.Permission, cfg.AutoApprove, cfg.AskSite = "full", true, nil }, 0, "The answer is 42."},
	} {
		t.Run(tt.name, func(t *testing.T) {
			asked := 0
			var output string
			runIn(t, t.TempDir(), []provider.Response{
				{ToolCalls: []provider.ToolCall{{ID: "1", Name: "fetch", Arguments: args}}, FinishReason: "tool_calls"},
				{ToolCalls: []provider.ToolCall{{ID: "2", Name: "finish", Arguments: json.RawMessage(`{"summary":"42"}`)}}, FinishReason: "tool_calls"},
			}, func(cfg *Config) {
				cfg.AskSite = func(_ context.Context, req tools.SiteRequest) (tools.Answer, error) {
					asked++
					return tools.Answer{Decision: tools.AllowOnce}, nil
				}
				cfg.OnTool = func(act ToolActivity) {
					if act.Name == "fetch" && act.Done {
						output = act.Output
					}
				}
				tt.edit(cfg)
			})
			if asked != tt.asked || !strings.Contains(output, tt.want) {
				t.Errorf("asked %d times, output %q; want %d and %q", asked, output, tt.asked, tt.want)
			}
		})
	}
}

func shellCall(t *testing.T, id string, argv ...string) provider.Response {
	t.Helper()
	args, err := json.Marshal(map[string]any{"argv": argv})
	if err != nil {
		t.Fatal(err)
	}
	return provider.Response{ToolCalls: []provider.ToolCall{{ID: id, Name: "shell", Arguments: args}}, FinishReason: "tool_calls"}
}

// runWithCommands runs a scripted goal in an empty folder and allows its commands.
func runWithCommands(t *testing.T, script []provider.Response) Outcome {
	t.Helper()
	return runIn(t, t.TempDir(), script, func(cfg *Config) {
		cfg.Interactive = true
		cfg.AskUser = func(_ context.Context, question string, _ []string) (string, error) {
			t.Errorf("unexpected question %q", question)
			return "", nil
		}
		cfg.AskCommand = func(context.Context, tools.CommandRequest) (tools.Answer, error) {
			return tools.Answer{Decision: tools.AllowOnce}, nil
		}
	})
}

func TestCommandThatChangesFilesIsVerified(t *testing.T) {
	out := runWithCommands(t, []provider.Response{
		shellCall(t, "1", "go", "mod", "init", "example.com/m"),
		writeCall(t, "2", "main.go", "package main\n\nfunc main() {}\n"),
		{Text: "Done."},
	})
	if out.State != StateDone || out.Reason != "verified" {
		t.Fatalf("Run() = %+v, want done verified", out)
	}
}

func TestCommandAloneCountsAsChange(t *testing.T) {
	out := runWithCommands(t, []provider.Response{
		shellCall(t, "1", "go", "mod", "init", "example.com/m"),
		{Text: "Done."},
		{Text: "There is nothing to test."},
	})
	if out.Reason == "answered" {
		t.Fatalf("Run() = %+v, want the new go.mod to be checked", out)
	}
}

func TestReadOnlyCommandNeedsNoVerify(t *testing.T) {
	out := runWithCommands(t, []provider.Response{
		shellCall(t, "1", "go", "version"),
		{Text: "You have Go."},
	})
	if out.State != StateDone || out.Reason != "answered" {
		t.Fatalf("Run() = %+v, want done answered", out)
	}
}

func TestCommandAfterFailedVerifyIsCheckedAgain(t *testing.T) {
	broken := writeCall(t, "2", "main_test.go", "package main\n\nfunc broken( {}\n")
	mod := writeCall(t, "1", "go.mod", "module example.com/m\n\ngo 1.21\n")
	done := provider.Response{Text: "All done."}
	verifies := 0
	out := runWithCommands(t, []provider.Response{mod, broken, done, shellCall(t, "3", "go", "version"), done, done})
	for _, msg := range out.History {
		if len(msg.Content) > 14 && msg.Content[:14] == "verify failed:" {
			verifies++
		}
	}
	if out.Reason != "verify_failed" || verifies != 2 {
		t.Fatalf("Run() = %s after %d failed checks, want verify_failed after 2", out.Reason, verifies)
	}
}
