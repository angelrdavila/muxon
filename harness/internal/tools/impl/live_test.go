package impl

import (
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestOnlyReadingARunningProcessIsLive(t *testing.T) {
	env, _ := commandEnv(t)
	p, _ := newProcess(t)
	run := func(args map[string]any, live bool) {
		t.Helper()
		if res := runProcess(t, p, env, args); res.Live != live {
			t.Errorf("%v = %+v, want live: %t", args, res, live)
		}
	}
	run(map[string]any{"action": "read"}, false)
	run(map[string]any{"action": "start", "name": "web", "argv": helperArgv(t, "sleep")}, false)
	run(map[string]any{"action": "read", "name": "web"}, true)
	run(map[string]any{"action": "read", "name": "zorp"}, false)
	run(map[string]any{"action": "stop", "name": "web"}, false)
	run(map[string]any{"action": "read", "name": "web"}, false)
	run(map[string]any{"action": "start", "name": "broken", "argv": helperArgv(t, "fail")}, false)
	run(map[string]any{"action": "read", "name": "broken"}, false)
}

func TestProcessWithAWebAddressTaintsEachGoalThatSeesIt(t *testing.T) {
	for address, want := range map[string]bool{"https://docs.example/feed": true, "http://localhost:3000": false} {
		p, set := newProcess(t)
		env, _ := commandEnv(t)
		runProcess(t, p, env, map[string]any{"action": "start", "name": "web", "argv": append(helperArgv(t, "sleep"), address)})
		if env.Session.Tainted != want {
			t.Errorf("Tainted = %t after the start with %s, want %t", env.Session.Tainted, address, want)
		}
		for _, action := range []string{"read", "stop", "read"} {
			next := *env
			next.Session = &tools.SessionState{}
			runProcess(t, NewProcess(set, true), &next, map[string]any{"action": action})
			if next.Session.Tainted != want {
				t.Errorf("Tainted = %t in a goal that calls %s with %s, want %t", next.Session.Tainted, action, address, want)
			}
		}
	}
}

func TestOnlyANewPageOfThisComputerIsLive(t *testing.T) {
	t.Parallel()
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		rw.WriteHeader(status)
		_, _ = io.WriteString(rw, strings.Repeat("a line\n", 5000))
	}))
	defer server.Close()
	w := newTestWeb(t)
	w.body("text/plain", "hello")
	far := w.tool.dial
	if res := w.fetch("http://docs.example/", 0); !res.OK || res.Live {
		t.Errorf("page of another computer = %+v, want it not live", res)
	}
	w.tool.dial = newFetch(net.DefaultResolver).dial
	if res := w.fetch(server.URL, 0); !res.OK || !res.Live {
		t.Errorf("page of this computer: OK = %t, live = %t, want both", res.OK, res.Live)
	}
	if res := w.fetch(server.URL, fetchModelBytes); !res.OK || res.Live {
		t.Errorf("rest of a kept page: OK = %t, live = %t, want it not live", res.OK, res.Live)
	}
	status = http.StatusInternalServerError
	if res := w.fetch(server.URL, 0); res.OK || res.Live {
		t.Errorf("error page: OK = %t, live = %t, want neither", res.OK, res.Live)
	}
	w.tool.dial = far
	if res := w.fetch("http://gone.example/", 0); res.OK || res.Live {
		t.Errorf("no answer: OK = %t, live = %t, want neither", res.OK, res.Live)
	}
}
