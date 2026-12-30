package impl

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

func newProcesses(t *testing.T) *process.Manager {
	t.Helper()
	m := process.NewManager(nil)
	t.Cleanup(func() {
		if err := m.Close(); err != nil {
			t.Error(err)
		}
	})
	return m
}

func runProcess(t *testing.T, tool *ProcessTool, env *tools.Env, args map[string]any) tools.Result {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	res, err := tool.Run(t.Context(), env, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func startArgs(t *testing.T, name string, steps ...string) map[string]any {
	t.Helper()
	return map[string]any{"action": "start", "name": name, "argv": testutil.Program(t, steps...)}
}

func readProcess(name string, wait int) map[string]any {
	return map[string]any{"action": "read", "name": name, "wait_seconds": wait}
}

func body(res tools.Result) string {
	_, text, _ := strings.Cut(res.Text, "\n")
	text, _, _ = strings.Cut(text, "\n</tool_result>")
	return text
}

func TestProcessStart(t *testing.T) {
	tests := []struct {
		name  string
		steps []string
		ok    bool
		want  string
	}{
		{"fails at once", []string{"say=Error: broken", "exit=3"}, false, "\"p\" ended with exit code 3\nError: broken"},
		{"ends at once", []string{"say=fine"}, true, "\"p\" ended with exit code 0\nfine"},
		{"keeps running", []string{"say=ready", "wait"}, true, "\"p\" is running\nready"},
		{"writes nothing", []string{"wait"}, true, "\"p\" is running\nno output yet"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			env, _ := commandEnv(t)
			res := runProcess(t, NewProcess(newProcesses(t)), env, startArgs(t, "p", tt.steps...))
			if got := body(res); res.OK != tt.ok || got != tt.want || res.Live {
				t.Errorf("start = %q (ok %t, live %t), want %q (ok %t)", got, res.OK, res.Live, tt.want, tt.ok)
			}
			if env.Session.CommandsRun != 1 {
				t.Errorf("CommandsRun = %d, want 1", env.Session.CommandsRun)
			}
		})
	}
}

func TestProcessRefuses(t *testing.T) {
	denied := func(context.Context, tools.CommandRequest) (tools.Answer, error) { return tools.Answer{}, nil }
	tests := []struct {
		name string
		args map[string]any
		edit func(*tools.Env)
		want string
	}{
		{"no action", map[string]any{}, nil, "unknown action"},
		{"other action", map[string]any{"action": "restart", "name": "web"}, nil, "unknown action"},
		{"no name", map[string]any{"action": "start", "argv": []string{"x"}}, nil, "needs a name"},
		{"no argv", map[string]any{"action": "start", "name": "web"}, nil, "argv must name a program"},
		{"text as argv", map[string]any{"action": "start", "name": "web", "argv": "npm run dev"}, nil, "argv is a list"},
		{"shell syntax", map[string]any{"action": "start", "name": "web", "argv": []string{"zorp", "&"}}, nil, "no shell is used"},
		{"missing program", map[string]any{"action": "start", "name": "web", "argv": []string{"muxon-no-such-program"}}, nil, "could not start"},
		{"outside", map[string]any{"action": "start", "name": "web", "argv": []string{"zorp"}, "cwd": ".."}, nil, ""},
		{"read of nothing", map[string]any{"action": "read", "name": "web"}, nil, "there are none"},
		{"stop of nothing", map[string]any{"action": "stop", "name": "web"}, nil, "there are none"},
		{"denied", map[string]any{"action": "start", "name": "web", "argv": []string{"zorp"}},
			func(env *tools.Env) { env.AutoApprove, env.AskCommand = false, denied }, "the user did not allow this command"},
		{"benchmark", map[string]any{"action": "start", "name": "web", "argv": []string{"zorp"}},
			func(env *tools.Env) { env.BenchmarkPolicy = &tools.BenchmarkPolicy{} }, "disabled in benchmark mode"},
		{"untrusted", map[string]any{"action": "start", "name": "web", "argv": []string{"zorp"}},
			func(env *tools.Env) { env.Trusted = false }, "not trusted"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			env, _ := commandEnv(t)
			if tt.edit != nil {
				tt.edit(env)
			}
			m := newProcesses(t)
			if res := runProcess(t, NewProcess(m), env, tt.args); res.OK || !strings.Contains(res.Text, tt.want) {
				t.Errorf("result = %+v, want a failure with %q", res, tt.want)
			}
			if len(m.List()) != 0 {
				t.Errorf("a process was started: %s", process.Names(m.List()))
			}
		})
	}
}

func TestProcessAsksForApproval(t *testing.T) {
	env, _ := commandEnv(t)
	env.AutoApprove, env.Approvals = false, tools.NewApprovals(false)
	var asked []tools.CommandRequest
	env.AskCommand = func(_ context.Context, req tools.CommandRequest) (tools.Answer, error) {
		asked = append(asked, req)
		return tools.Answer{Decision: tools.AllowSession}, nil
	}
	tool := NewProcess(newProcesses(t))
	args := startArgs(t, "web", "wait")
	for _, step := range []map[string]any{args, args, {"action": "stop", "name": "web"}, args, {"action": "list"}, readProcess("web", 0)} {
		runProcess(t, tool, env, step)
	}
	if len(asked) != 1 || !asked[0].KeepRunning || asked[0].Dir != "." {
		t.Errorf("asked %+v, want one request for a command that keeps running", asked)
	}
}

func TestProcessReadAndStop(t *testing.T) {
	t.Parallel()
	env, _ := commandEnv(t)
	m := newProcesses(t)
	tool := NewProcess(m)
	if res := runProcess(t, tool, env, map[string]any{"action": "list"}); !res.OK || res.Live || body(res) != "no processes" {
		t.Errorf("list = %+v", res)
	}
	runProcess(t, tool, env, startArgs(t, "web", "say=ready", "sleep=3s", "say=request", "wait"))
	steps := []struct {
		args map[string]any
		live bool
		want string
	}{
		{readProcess("web", 0), true, "\"web\" is running\nnothing new; set wait_seconds to wait for more. The output so far:\nready"},
		{readProcess("web", 60), true, "\"web\" is running\nrequest"},
		{readProcess("web", 1), true, "\"web\" is running\nnothing new. The output so far:\nready\nrequest"},
		{map[string]any{"action": "stop", "name": "web"}, false, "\"web\" was stopped by you\nnothing new. The output so far:\nready\nrequest"},
		{readProcess("web", 60), false, "\"web\" was stopped by you\nnothing new. The output so far:\nready\nrequest"},
	}
	for _, step := range steps {
		res := runProcess(t, tool, env, step.args)
		if got := body(res); !res.OK || got != step.want || res.Live != step.live {
			t.Errorf("%v = %q (ok %t, live %t), want %q (live %t)", step.args, got, res.OK, res.Live, step.want, step.live)
		}
	}
	res := runProcess(t, tool, env, map[string]any{"action": "list"})
	if got := body(res); res.Live || !strings.HasPrefix(got, `"web" was stopped by you: `) || !strings.HasSuffix(got, "say=ready sleep=3s say=request wait") {
		t.Errorf("list = %q (live %t)", got, res.Live)
	}
	if res := runProcess(t, tool, env, readProcess("api", 0)); res.OK || !strings.Contains(res.Text, "there are: web") {
		t.Errorf("read of another name = %+v", res)
	}
}

func TestProcessOutputIsPlainAndRedacted(t *testing.T) {
	t.Parallel()
	env, _ := commandEnv(t)
	tool := NewProcess(newProcesses(t))
	res := runProcess(t, tool, env, startArgs(t, "web",
		`raw=\x1b[32mgreen\x1b[0m\x1b]0;title\x07 \xff\xfe tab\there\x00\x08\n`,
		`raw=10%\r100%\r\n`, "say=ZORP_API_KEY=hidden", "raw=key sk-abcdefgh", "sleep=4s", "raw=ijklmnop\\n", "wait"))
	want := "\"web\" is running\ngreen \uFFFD tab\there\n10%\n100%\nZORP_API_KEY=[REDACTED]\nkey sk-[REDACTED]"
	if got := body(res); got != want {
		t.Errorf("start = %q, want %q", got, want)
	}
	if res = runProcess(t, tool, env, readProcess("web", 30)); body(res) != "\"web\" is running\nkey sk-[REDACTED]" {
		t.Errorf("read = %q, want the whole line again", body(res))
	}
}

func TestProcessOutputIsCapped(t *testing.T) {
	t.Parallel()
	env, _ := commandEnv(t)
	res := runProcess(t, NewProcess(newProcesses(t)), env, startArgs(t, "web", "say=first", "flood"))
	if got := body(res); !res.OK || len(got) > 17<<10 || !strings.Contains(got, earlierOutput) || strings.Contains(got, "first") {
		t.Errorf("start returned %d bytes: %.200q", len(got), got)
	}
}

func TestProcessHidesProviderKeys(t *testing.T) {
	t.Setenv("CUSTOM_MODEL_KEY", "hidden-value")
	env, _ := commandEnv(t)
	env.ScrubKeys = []string{"CUSTOM_MODEL_KEY"}
	if res := runProcess(t, NewProcess(newProcesses(t)), env, startArgs(t, "p", "env=CUSTOM_MODEL_KEY")); !strings.Contains(res.Text, `CUSTOM_MODEL_KEY=""`) {
		t.Errorf("result = %+v, want an empty key", res)
	}
}

func TestProcessWithWebAddressTaintsLaterGoals(t *testing.T) {
	env, _ := commandEnv(t)
	m := newProcesses(t)
	args := startArgs(t, "web", "say=https://zorp.example/x", "wait")
	runProcess(t, NewProcess(m), env, args)
	if !env.Session.Tainted {
		t.Error("the goal that started it is not tainted")
	}
	later := *env
	later.Session = &tools.SessionState{}
	tool := NewProcess(m)
	if runProcess(t, tool, &later, map[string]any{"action": "list"}); later.Session.Tainted {
		t.Error("the list tainted a goal")
	}
	if runProcess(t, tool, &later, readProcess("web", 0)); !later.Session.Tainted {
		t.Error("the output did not taint a later goal")
	}
}

func TestProcessStartIsCancelled(t *testing.T) {
	env, _ := commandEnv(t)
	m := newProcesses(t)
	raw, err := json.Marshal(startArgs(t, "web", "wait"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	began := time.Now()
	if _, err := NewProcess(m).Run(ctx, env, raw); err != nil {
		t.Fatal(err)
	}
	if took := time.Since(began); took >= processMoment || len(m.Running()) != 1 {
		t.Errorf("returned after %s with %d processes, want the process to go on after a cancel", took, len(m.Running()))
	}
	env.AutoApprove = false
	env.AskCommand = func(context.Context, tools.CommandRequest) (tools.Answer, error) {
		return tools.Answer{}, errors.New("cancelled")
	}
	if res := runProcess(t, NewProcess(m), env, startArgs(t, "other", "wait")); res.OK || len(m.Running()) != 1 {
		t.Errorf("start without an answer = %+v", res)
	}
}

func TestProcessChangesFiles(t *testing.T) {
	marker := regexp.MustCompile(`"p" [a-z ]+`)
	tests := []struct {
		name string
		// run does something after a process that writes later was started.
		run func(t *testing.T, tool *ProcessTool, m *process.Manager, env *tools.Env)
	}{
		{"read", func(t *testing.T, tool *ProcessTool, _ *process.Manager, env *tools.Env) {
			runProcess(t, tool, env, readProcess("p", 30))
		}},
		{"list", func(t *testing.T, tool *ProcessTool, m *process.Manager, env *tools.Env) {
			m.Find("p").WaitForOutput(t.Context(), 30*time.Second)
			runProcess(t, tool, env, map[string]any{"action": "list"})
		}},
		{"stop", func(t *testing.T, tool *ProcessTool, m *process.Manager, env *tools.Env) {
			m.Find("p").WaitForOutput(t.Context(), 30*time.Second)
			runProcess(t, tool, env, map[string]any{"action": "stop", "name": "p"})
		}},
		{"end of the goal", func(t *testing.T, tool *ProcessTool, m *process.Manager, _ *tools.Env) {
			m.Find("p").WaitForOutput(t.Context(), 30*time.Second)
			tool.NoteChanges()
		}},
		{"stopped by the user", func(t *testing.T, tool *ProcessTool, m *process.Manager, _ *tools.Env) {
			p := m.Find("p")
			p.WaitForOutput(t.Context(), 30*time.Second)
			if err := p.Stop(process.ByUser); err != nil {
				t.Error(err)
			}
			tool.NoteChanges()
		}},
	}
	for _, tt := range tests {
		for _, later := range []bool{false, true} {
			name := tt.name
			if later {
				name += " in a later goal"
			}
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				env, ws := commandEnv(t)
				m := newProcesses(t)
				tool := NewProcess(m)
				res := runProcess(t, tool, env, startArgs(t, "p", "sleep=4s", "file=app.test.js", "say=written", "wait"))
				if ws.Changed() || marker.FindString(res.Text) != `"p" is running` {
					t.Fatalf("Changed() = %t after %q", ws.Changed(), res.Text)
				}
				if later {
					tool = NewProcess(m)
					tool.Watch(env)
				}
				tt.run(t, tool, m, env)
				if !ws.Changed() {
					t.Error("Changed() = false after the process wrote a file")
				}
				if got := env.Session.CandidateTestFiles; len(got) != 1 || got[0] != "app.test.js" {
					t.Errorf("CandidateTestFiles = %v, want app.test.js", got)
				}
			})
		}
	}
}

func TestProcessWithoutEndOfChanges(t *testing.T) {
	env, ws := commandEnv(t)
	tool := NewProcess(newProcesses(t))
	runProcess(t, tool, env, startArgs(t, "p", "files=out.txt", "wait"))
	revision := ws.Revision()
	if revision == 0 {
		t.Fatal("the first change was not noted")
	}
	for range 3 {
		time.Sleep(20 * time.Millisecond)
		runProcess(t, tool, env, readProcess("p", 0))
	}
	if ws.Revision() != revision {
		t.Errorf("Revision() went from %d to %d, want the process to count once", revision, ws.Revision())
	}
}

func TestChangesWithoutAProcessAreNotNoted(t *testing.T) {
	env, ws := commandEnv(t)
	m := newProcesses(t)
	tool := NewProcess(m)
	tool.Watch(env)
	write := func(name string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(ws.Root(), name), []byte("by the user"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	write("a.txt")
	tool.NoteChanges()
	runProcess(t, tool, env, startArgs(t, "p", "exit=0"))
	write("b.txt")
	tool.NoteChanges()
	if ws.Changed() {
		t.Error("Changed() = true although no process ran")
	}
}

func TestProcessLeavesTheModelsTestsAlone(t *testing.T) {
	env, ws := commandEnv(t)
	tool := NewProcess(newProcesses(t))
	if err := ws.WriteFile("new.test.js", []byte("one")); err != nil {
		t.Fatal(err)
	}
	env.Session.NoteCandidateTestFile("new.test.js")
	runProcess(t, tool, env, startArgs(t, "p", "wait"))
	if err := ws.WriteFile("new.test.js", []byte("two and more")); err != nil {
		t.Fatal(err)
	}
	tool.NoteChanges()
	if env.Session.ProtectedTestEdit || len(env.Session.ProtectedFilesChanged) > 0 {
		t.Errorf("a test that the model wrote counts as protected: %v", env.Session.ProtectedFilesChanged)
	}
}
