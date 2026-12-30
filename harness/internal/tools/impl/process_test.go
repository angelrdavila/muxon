package impl

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

func runProcess(t *testing.T, p *Process, env *tools.Env, args map[string]any) tools.Result {
	t.Helper()
	raw, err := json.Marshal(args)
	if err != nil {
		t.Fatal(err)
	}
	res, err := p.Run(context.Background(), env, raw)
	if err != nil {
		t.Fatal(err)
	}
	return res
}

func newProcess(t *testing.T) (*Process, *process.Set) {
	t.Helper()
	set := process.NewSet()
	t.Cleanup(set.Close)
	return NewProcess(set, true), set
}

func TestProcessLifecycle(t *testing.T) {
	env, _ := commandEnv(t)
	p, set := newProcess(t)
	argv := helperArgv(t, "sleep")

	started := runProcess(t, p, env, map[string]any{"action": "start", "name": "web", "argv": argv})
	if !started.OK || !strings.Contains(started.Text, "web is running") || !strings.Contains(started.Text, "started") {
		t.Fatalf("start = %+v, want running with the first output", started)
	}
	if again := runProcess(t, p, env, map[string]any{"action": "start", "name": "web", "argv": argv}); again.OK || !strings.Contains(again.Text, "already running") {
		t.Errorf("second start = %+v, want already running", again)
	}
	if read := runProcess(t, p, env, map[string]any{"action": "read"}); !read.OK || !strings.Contains(read.Text, "started") {
		t.Errorf("read = %+v, want the output", read)
	}
	if stopped := runProcess(t, p, env, map[string]any{"action": "stop", "name": "web"}); !stopped.OK || !strings.Contains(stopped.Text, "web stopped") {
		t.Errorf("stop = %+v", stopped)
	}
	if live := set.Live(); len(live) != 0 {
		t.Errorf("%d processes still run after stop", len(live))
	}
	if read := runProcess(t, p, env, map[string]any{"action": "read", "name": "web"}); !strings.Contains(read.Text, "web stopped") {
		t.Errorf("read after stop = %+v, want that it was stopped", read)
	}
	if read := runProcess(t, p, env, map[string]any{"action": "read", "name": "zorp"}); read.OK || !strings.Contains(read.Text, "known: web") {
		t.Errorf("read of an unknown name = %+v, want the known ones", read)
	}
}

func TestProcessReportsCrash(t *testing.T) {
	env, _ := commandEnv(t)
	p, _ := newProcess(t)
	res := runProcess(t, p, env, map[string]any{"action": "start", "name": "web", "argv": helperArgv(t, "fail")})
	if res.OK || !strings.Contains(res.Text, "exited with code 3") || !strings.Contains(res.Text, "Error: broken") {
		t.Errorf("start = %+v, want the crash and its output", res)
	}
}

func TestProcessThatTheUserStopped(t *testing.T) {
	env, _ := commandEnv(t)
	p, set := newProcess(t)
	runProcess(t, p, env, map[string]any{"action": "start", "name": "web", "argv": helperArgv(t, "sleep")})
	set.Live()[0].StopByUser()
	later := NewProcess(set, true)
	if res := runProcess(t, later, env, map[string]any{"action": "read"}); !strings.Contains(res.Text, "stopped by the user") {
		t.Errorf("read = %+v, want that the user stopped it", res)
	}
}

func TestProcessStartNeedsApproval(t *testing.T) {
	env, _ := commandEnv(t)
	env.AutoApprove = false
	env.AskCommand = func(context.Context, tools.CommandRequest) (tools.CommandAnswer, error) {
		return tools.CommandAnswer{Decision: tools.Deny}, nil
	}
	p, set := newProcess(t)
	if res := runProcess(t, p, env, map[string]any{"action": "start", "argv": helperArgv(t, "sleep")}); res.OK || len(set.List()) != 0 {
		t.Errorf("start = %+v with %d processes, want it declined", res, len(set.List()))
	}
}

func TestReadingAProcessLeavesEditsToTheirOwnCheckpoint(t *testing.T) {
	env, ws := commandEnv(t)
	store := checkpoint.New(ws.Root(), "s")
	env.Checkpoints = store
	p, _ := newProcess(t)
	runProcess(t, p, env, map[string]any{"action": "start", "name": "web", "argv": helperArgv(t, "sleep")})
	store.Begin()
	if res := runToolArgs(t, NewWrite(), env, map[string]any{"path": "a.txt", "content": "new"}); !res.OK {
		t.Fatalf("write = %+v", res)
	}
	if err := store.Seal(); err != nil {
		t.Fatal(err)
	}
	store.Begin()
	runProcess(t, p, env, map[string]any{"action": "read", "name": "web"})
	if res, err := store.Undo(); err != nil || len(res.Restored) != 1 {
		t.Errorf("Undo() = %+v, %v, want the edit undone", res, err)
	}
	if _, err := store.Undo(); !errors.Is(err, checkpoint.ErrNone) {
		t.Errorf("second Undo() error = %v, want nothing left from reading", err)
	}
}
