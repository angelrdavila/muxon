package director

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// serverArgv is a program that runs until it is stopped. More arguments mean nothing to it.
func serverArgv(t *testing.T, more ...string) []string {
	t.Helper()
	t.Setenv("MUXON_TEST_LOCK", filepath.Join(t.TempDir(), "lock"))
	return append([]string{os.Args[0], "-test.run=^TestServer$", "-test.v"}, more...)
}

func TestCallsThatCanReturnSomethingNewAreNoLoop(t *testing.T) {
	site := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/broken" {
			w.WriteHeader(http.StatusInternalServerError)
		}
		_, _ = io.WriteString(w, "hello")
	}))
	defer site.Close()
	start := func(argv ...string) provider.Response {
		return processCall(t, "s", map[string]any{"action": "start", "name": "p", "argv": argv})
	}
	read := processCall(t, "r", map[string]any{"action": "read", "name": "p"})
	fetch := func(path string) provider.Response {
		args, err := json.Marshal(map[string]string{"url": site.URL + path})
		if err != nil {
			t.Fatal(err)
		}
		return provider.Response{ToolCalls: []provider.ToolCall{{ID: "f", Name: "fetch", Arguments: args}}, FinishReason: "tool_calls"}
	}
	server := serverArgv(t)
	for _, tt := range []struct {
		name   string
		before []provider.Response
		again  provider.Response
		loop   bool
	}{
		{"read a running process", []provider.Response{start(server...)}, read, false},
		{"read a process that ended", []provider.Response{start(os.Args[0], "-test.run=^$")}, read, true},
		{"read a process that failed", []provider.Response{start(os.Args[0], "-no-such-flag")}, read, true},
		{"start a process that fails", nil, start(os.Args[0], "-no-such-flag"), true},
		{"fetch from this computer", nil, fetch("/"), false},
		{"fetch an error from this computer", nil, fetch("/broken"), true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			script := slices.Concat(tt.before, slices.Repeat([]provider.Response{tt.again}, 4), []provider.Response{{Text: "Done."}, {Text: "Done."}})
			out := runIn(t, t.TempDir(), script, func(cfg *Config) {
				cfg.Interactive, cfg.Permission = true, "full"
			})
			history := historyText(out.History)
			if loop := strings.Contains(history, "without progress"); loop != tt.loop {
				t.Errorf("loop = %t, want %t:\n%.2000s", loop, tt.loop, history)
			}
		})
	}
}

// TestProcessTaintsTheNextGoal checks that auto mode asks again once a goal has seen the
// output of a process that an earlier goal started with a web address.
func TestProcessTaintsTheNextGoal(t *testing.T) {
	dir := t.TempDir()
	set := process.NewSet()
	t.Cleanup(set.Close)
	approvals := tools.NewApprovals(true)
	approvals.SetAuto(true)
	var asked []string
	goal := func(script ...provider.Response) {
		t.Helper()
		asked = nil
		runIn(t, dir, append(script, provider.Response{Text: "Done."}), func(cfg *Config) {
			cfg.Interactive, cfg.Processes, cfg.Approvals = true, set, approvals
			cfg.AskCommand = func(_ context.Context, req tools.CommandRequest) (tools.Answer, error) {
				asked = append(asked, fmt.Sprintf("%s, web content: %t", tools.FormatCommand(req.Argv), req.WebContent))
				return tools.Answer{Decision: tools.AllowOnce}, nil
			}
		})
	}
	command := shellCall(t, "c", "go", "version")
	goal(processCall(t, "s", map[string]any{"action": "start", "name": "feed", "argv": serverArgv(t, "https://docs.example/feed")}))
	if len(set.Live()) != 1 {
		t.Fatal("the process did not go on after the goal")
	}
	if goal(command); len(asked) != 0 {
		t.Errorf("asked about %q in a goal that did not read the process", asked)
	}
	goal(processCall(t, "r", map[string]any{"action": "read"}), command)
	if want := []string{"go version, web content: true"}; !slices.Equal(asked, want) {
		t.Errorf("asked about %q after the process was read, want %q", asked, want)
	}
}
