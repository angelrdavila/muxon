//go:build unix

package browser

import (
	"errors"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/systeminfo"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// checkNoProcess fails when a part of the browser still runs. All of them are in its
// process group.
func checkNoProcess(t *testing.T, p *subproc.Process) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for {
		err := syscall.Kill(-p.State().Pid(), 0)
		if errors.Is(err, syscall.ESRCH) {
			return
		}
		if time.Now().After(deadline) {
			t.Errorf("a process of the browser is left (%v)", err)
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
}

// TestCloseAFrozenBrowser closes a browser that can't react when it is asked to end.
func TestCloseAFrozenBrowser(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	u := newUser(t)
	u.open(s.URL)
	e := u.b.engine
	found, err := call(t.Context(), e.conn, "", systeminfo.GetProcessInfo, cdp.Empty{})
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range found.ProcessInfo {
		if err := syscall.Kill(int(p.ID), syscall.SIGSTOP); err != nil {
			t.Error(err)
		}
	}
	start := time.Now()
	if err := u.b.Close(); err != nil {
		t.Error(err)
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("closing took %s", took)
	}
	checkGone(t, e)
}
