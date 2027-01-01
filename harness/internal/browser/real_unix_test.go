//go:build unix

package browser

import (
	"errors"
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/systeminfo"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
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

// TestRemoveSockets removes the folder of a socket, and nothing that has other files.
func TestRemoveSockets(t *testing.T) {
	t.Parallel()
	profile, sockets, files := t.TempDir(), filepath.Join(t.TempDir(), "a"), t.TempDir()
	if err := os.Mkdir(sockets, 0o700); err != nil {
		t.Fatal(err)
	}
	for link, target := range map[string]string{
		filepath.Join(sockets, "cookie"): "4711",
		filepath.Join(profile, "cookie"): "4711",
		filepath.Join(profile, "socket"): filepath.Join(sockets, "socket"),
		filepath.Join(profile, "gone"):   filepath.Join(sockets, "not", "there"),
		filepath.Join(profile, "file"):   filepath.Join(files, "a.txt"),
	} {
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(files, "a.txt"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := removeSockets(profile); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(sockets); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the folder of the socket is still there (%v)", err)
	}
	if _, err := os.Stat(filepath.Join(files, "a.txt")); err != nil {
		t.Errorf("a file outside of the profile is gone: %v", err)
	}
}

// TestStartDuringAnUpdate starts a browser that the system ends at first, as it does while
// an update replaces its files.
func TestStartDuringAnUpdate(t *testing.T) {
	t.Parallel()
	testutil.NeedBrowser(t, Find)
	installed, err := Find("")
	if err != nil {
		t.Fatal(err)
	}
	updated := filepath.Join(t.TempDir(), "updated")
	b := New(Options{Path: script(t, "if mkdir '"+updated+"' 2>/dev/null; then kill -9 $$; fi\nexec '"+installed+"' \"$@\"\n")})
	closeAfter(t, b)
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	if _, err := b.Open(t.Context(), anywhere, address(t, s.URL)); err != nil {
		t.Error(err)
	}
	if _, err := os.Stat(updated); err != nil {
		t.Error("the first start did not fail:", err)
	}
}
