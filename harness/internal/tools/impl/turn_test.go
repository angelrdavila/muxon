package impl

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestCommandsTakeTurnsAndYield(t *testing.T) {
	t.Setenv(subproc.YieldsEnv, "")
	env, _ := commandEnv(t)
	env.CommandTimeout = 20 * time.Second
	var limit time.Duration
	taken, released := 0, 0
	env.TakeTurn = func(_ context.Context, _ []string, asked time.Duration) (func(), error) {
		limit = asked
		taken++
		time.Sleep(1500 * time.Millisecond)
		return func() { released++ }, nil
	}
	argv := testutil.Program(t, "sleep=50ms", "priority")
	if res := runShell(t, env, map[string]any{"argv": argv, "timeout_seconds": 1}); !res.OK || !strings.Contains(res.Text, "low=true") || limit != time.Second {
		t.Errorf("shell = %+v with the limit %s, want a low priority, and that waiting does not count", res, limit)
	}
	env.FilterCommand = `"` + argv[0] + `" ` + strings.Join(argv[1:], " ") + " say={filter}"
	res, err := NewTest().Run(t.Context(), env, json.RawMessage(`{"filter":"zorp"}`))
	if err != nil || !res.OK || !strings.Contains(res.Text, "low=true") || !strings.Contains(res.Text, "zorp") || limit != env.CommandTimeout {
		t.Errorf("test = %+v, %v with the limit %s", res, err, limit)
	}
	if taken != 2 || released != 2 {
		t.Errorf("%d turns taken and %d given back, want 2", taken, released)
	}
	p, _ := newProcess(t)
	if res := runProcess(t, p, env, map[string]any{"action": "start", "name": "zorp", "argv": testutil.Program(t, "sleep=50ms", "priority", "wait")}); !res.OK || !strings.Contains(res.Text, "low=true") || taken != 2 {
		t.Errorf("process = %+v after %d turns, want a low priority and no turn", res, taken)
	}
}

func TestACommandThatWaitsCanBeStopped(t *testing.T) {
	t.Parallel()
	env, _ := commandEnv(t)
	env.TakeTurn = func(context.Context, []string, time.Duration) (func(), error) { return func() {}, context.Canceled }
	if res := runShell(t, env, map[string]any{"argv": testutil.Program(t, "file=ran")}); res.OK || !strings.Contains(res.Text, "before it started") {
		t.Errorf("shell = %+v", res)
	}
}
