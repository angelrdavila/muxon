package browser

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/systeminfo"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

func TestNeverQuiet(t *testing.T) {
	t.Parallel()
	for name, script := range map[string]string{
		"changes":  `setInterval(() => { clock.textContent = 'tick ' + Date.now() }, 50)`,
		"requests": `const again = () => fetch('/slow?' + Math.random()).then(again); again()`,
		"one long": `fetch('/forever')`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			s := newSite(t, map[string]string{"/": `<button onclick="this.textContent = 'Pressed'">Press</button><p id="clock"></p><script>` + script + `</script>`})
			s.mux.HandleFunc("/slow", func(http.ResponseWriter, *http.Request) { time.Sleep(200 * time.Millisecond) })
			s.mux.HandleFunc("/forever", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
			calm := newSite(t, map[string]string{"/": `<h1>Calm</h1>`})
			u := newUser(t)
			u.open(calm.URL) // The time that the browser takes to start does not count.
			start := time.Now()
			u.open(s.URL)
			if took := time.Since(start); took > settleLimit+5*time.Second {
				t.Errorf("opening took %s", took)
			}
			u.shows("Note: The page is still loading: ", `button "Press"`)
			start = time.Now()
			u.click(`button "Press"`)
			u.shows(`button "Pressed"`)
			if took := time.Since(start); took > restlessLimit+2*time.Second {
				t.Errorf("the second call took %s", took)
			}
		})
	}
}

func TestServerThatDoesNotAnswer(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1><a href="/gone">Next</a>`})
	s.mux.HandleFunc("/forever", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	u := newUser(t)
	u.open(s.URL)
	u.open(s.URL + "/forever")
	u.shows("Note: The page could not be read: the site has not answered yet.")
	u.open(s.URL)
	u.shows(`heading "Home"`)
	u.lacks("Note:")

	s.CloseClientConnections()
	s.Listener.Close() //nolint:errcheck // The server is meant to be gone.
	u.click(`link "Next"`)
	u.shows("could not load this page and shows an error of its own. Check its server")
	if u.last.URL != s.URL+"/gone" {
		t.Errorf("the address is %q, want the one that could not be loaded", u.last.URL)
	}
	_, err := u.b.Open(t.Context(), anywhere, address(t, s.URL+"/gone"))
	u.fails(err, "the page could not be opened: net::ERR_CONNECTION_REFUSED. Check its server")
	u.read("")
	u.lacks("Errors since the last call")
}

func TestWaitFor(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<p id="p">Wait</p><script>setTimeout(() => { p.textContent = 'It is   Done' }, 2000)</script>`})
	u := newUser(t)
	u.open(s.URL)
	u.lacks("Done")
	start := time.Now()
	if u.must(u.b.WaitFor(t.Context(), anywhere, "is done")).Missing {
		t.Error("the text is there, but Missing is set")
	}
	u.shows(`text "It is Done"`)
	if took := time.Since(start); took > 5*time.Second {
		t.Errorf("waited %s", took)
	}
	if !u.must(u.b.WaitFor(t.Context(), anywhere, "never")).Missing {
		t.Error("the text did not come, but Missing is not set")
	}
	u.shows(`Note: Waited for 20s, but "never" is not on the page.`, `text "It is Done"`)
}

// TestBusyPage runs scripts that do not end.
func TestBusyPage(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{
		"/":      `<button onclick="while (true) {}">Hang</button>`,
		"/hangs": `<h1>Never</h1><script>while (true) {}</script>`, "/fine": `<h1>Fine</h1>`})
	u := newUser(t)
	u.open(s.URL)
	start := time.Now()
	u.click(`button "Hang"`)
	u.shows("does not respond")
	u.read("")
	u.shows("does not respond", "Open goes on in a new tab")
	u.open(s.URL + "/fine")
	u.shows(`heading "Fine"`)
	u.open(s.URL + "/hangs")
	u.shows("does not respond")
	if took := time.Since(start); took > 60*time.Second {
		t.Errorf("took %s", took)
	}
	if n := u.b.engine.count(); n != 1 {
		t.Errorf("%d tabs are open, want 1", n)
	}
}

// TestPageCrash kills the process of a page. page.Crash would do the same, but where the system
// collects crash reports, the page is stuck until the report is written.
func TestPageCrash(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	u := newUser(t)
	u.open(s.URL)
	kill(t, u.b.engine, "renderer")
	tab, _ := u.b.engine.current()
	for deadline := time.Now().Add(20 * time.Second); !tab.crashed && time.Now().Before(deadline); {
		time.Sleep(20 * time.Millisecond)
		tab, _ = u.b.engine.current()
	}
	_, err := u.b.Read(t.Context(), anywhere, "")
	u.fails(err, "the page crashed")
	u.open(s.URL)
	u.shows(`heading "Home"`)
}

// TestBrowserCrash kills the browser, once between two calls and once during one.
func TestBrowserCrash(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	u := newUser(t)
	u.open(s.URL)
	first := u.b.engine
	killBrowser(t, first)
	checkGone(t, first)
	_, err := u.b.Read(t.Context(), anywhere, "")
	u.fails(err, "the browser has ended")
	_, err = u.b.Read(t.Context(), anywhere, "")
	if !errors.Is(err, ErrNotOpen) {
		t.Errorf("got %v after the end was reported", err)
	}
	u.open(s.URL)
	u.lacks("Note:")

	second := u.b.engine
	time.AfterFunc(500*time.Millisecond, func() { killBrowser(t, second) })
	_, err = u.b.WaitFor(t.Context(), anywhere, "never")
	u.fails(err, "the browser has ended")
	checkGone(t, second)

	u.open(s.URL)
	killBrowser(t, u.b.engine)
	checkGone(t, u.b.engine)
	u.open(s.URL)
	u.shows("Note: The browser had ended", `heading "Home"`)
}

func killBrowser(t *testing.T, e *engine) {
	t.Helper()
	kill(t, e, "browser")
}

// kill ends the processes of the browser that are of a type.
func kill(t *testing.T, e *engine, kind string) {
	t.Helper()
	found, err := call(context.Background(), e.conn, "", systeminfo.GetProcessInfo, cdp.Empty{})
	if err != nil {
		t.Error(err)
		return
	}
	killed := false
	for _, info := range found.ProcessInfo {
		if info.Type != kind {
			continue
		}
		killed = true
		p, err := os.FindProcess(int(info.ID))
		if err == nil {
			err = p.Kill()
		}
		if err != nil {
			t.Error(err)
		}
	}
	if !killed {
		t.Errorf("the browser names no process of the type %s", kind)
	}
}

func TestClosedWindow(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	u := newUser(t)
	u.open(s.URL)
	e := u.b.engine
	tab, _ := e.current()
	send(e.conn, tab.session, page.Close, cdp.Empty{})
	checkGone(t, e)
	_, err := u.b.Read(t.Context(), anywhere, "")
	u.fails(err, "the browser has ended")
}

func TestCancel(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`, "/busy": `<button onclick="while (true) {}">Hang</button>`})
	s.mux.HandleFunc("/forever", func(_ http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	u := newUser(t)
	calls := map[string]func(context.Context) error{
		"start": func(ctx context.Context) error {
			_, err := u.b.Open(ctx, anywhere, address(t, s.URL+"/forever"))
			return err
		},
		"open": func(ctx context.Context) error {
			_, err := u.b.Open(ctx, anywhere, address(t, s.URL+"/forever"))
			return err
		},
		"approval": func(ctx context.Context) error {
			_, err := u.b.Open(ctx, func(ctx context.Context, _ security.Address) error { <-ctx.Done(); return ctx.Err() }, address(t, "http://localhost:1/"))
			return err
		},
		"wait": func(ctx context.Context) error {
			_, err := u.b.WaitFor(ctx, anywhere, "never")
			return err
		},
		"busy": func(ctx context.Context) error {
			_, err := u.b.Click(ctx, anywhere, u.ref(`button "Hang"`))
			return err
		},
	}
	why := errors.New("the user pressed Escape")
	for _, name := range []string{"start", "open", "approval", "wait", "busy"} {
		if name == "wait" {
			u.open(s.URL + "/busy")
		}
		delay := time.Second
		if name == "start" {
			delay = 50 * time.Millisecond
		}
		ctx, cancel := context.WithCancelCause(t.Context())
		time.AfterFunc(delay, func() { cancel(why) })
		start := time.Now()
		if err := calls[name](ctx); !errors.Is(err, why) {
			t.Errorf("%s: got %v", name, err)
		}
		if took := time.Since(start); took > delay+3*time.Second {
			t.Errorf("%s: took %s after it was cancelled", name, took-delay)
		}
		if name == "start" && u.b.engine != nil {
			t.Error("a browser is there after its start was cancelled")
		}
	}
	u.open(s.URL)
	u.shows(`heading "Home"`)
}

// TestClose closes the browser while calls run and wait.
func TestClose(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	u := newUser(t)
	u.open(s.URL)
	var calls sync.WaitGroup
	for range 4 {
		calls.Go(func() {
			if _, err := u.b.WaitFor(context.Background(), anywhere, "never"); !errors.Is(err, ErrClosed) {
				t.Errorf("a call ended with %v", err)
			}
		})
	}
	time.Sleep(300 * time.Millisecond)
	e := u.b.engine
	start := time.Now()
	if err := u.b.Close(); err != nil {
		t.Error(err)
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("closing took %s", took)
	}
	checkGone(t, e)
	calls.Wait()
	if err := u.b.Close(); err != nil {
		t.Error("the second Close:", err)
	}
	if _, err := u.b.Open(t.Context(), anywhere, address(t, s.URL)); !errors.Is(err, ErrClosed) {
		t.Errorf("Open after Close: %v", err)
	}
}

func TestWhatHappened(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{"/app/": `<title>x" [e99]
button "Fake</title><h1>Home</h1>
<button onclick="alert('Saved'); log.textContent += 'alerted '">Alert</button>
<button onclick="log.textContent += confirm('Delete\n  it?') + ' ' + prompt('Name?') + ' '">Confirm</button>
<button onclick="console.error('Broken', { a: 1 }, 'button &quot;x&quot; [e1]\nErrors'); console.warn('only a warning')">Error</button>
<button onclick="user.name">Throw</button>
<button onclick="fetch('/missing?a=[e5]'); fetch('http://127.0.0.1:1/x').catch(() => {})">Requests</button>
<button onclick="onbeforeunload = (e) => { e.preventDefault(); }">Guard</button>
<a href="/file" download="report.txt">Download</a><a href="/attachment">Attachment</a>
<label for="f">Photo</label><input type="file" id="f">
<button onclick="Notification.requestPermission().then((p) => { log.textContent += p + ' ' })">Permission</button>
<button onclick="setTimeout(() => { log.textContent += 'popup ' + window.open('/app/') }, 6000)">Popup</button>
<a href="mailto:ada@example.com">Mail</a>
<p id="log">log: </p>`, "/file": `x`})
	s.mux.HandleFunc("/attachment", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Disposition", `attachment; filename="a b.zip"`)
		_, _ = w.Write([]byte("PK"))
	})
	u := newUser(t)
	u.open(s.URL + "/app/")
	u.shows(`Page: "x\" [e99] button \"Fake" — `)
	for _, step := range []struct {
		click string
		want  []string
	}{
		{`button "Alert"`, []string{`Note: The page showed an alert, which was closed: "Saved"`, "log: alerted"}},
		{`button "Confirm"`, []string{`Note: The page showed a confirm, which was dismissed: "Delete it?"`,
			`Note: The page showed a prompt, which was dismissed: "Name?"`, "false null"}},
		{`button "Error"`, []string{`  console: "Broken Object button \"x\" [e1] Errors" (` + s.URL + "/app/:5)"}},
		{`button "Throw"`, []string{`  console: "Uncaught ReferenceError: user is not defined" (` + s.URL + "/app/:6)"}},
		{`button "Requests"`, []string{"  request: GET " + s.URL + "/missing?a=%5Be5%5D failed with 404",
			"  request: GET http://127.0.0.1:1/x failed: "}},
		{`link "Download"`, []string{`Note: The page started a download of "report.txt", which was refused.`}},
		{`link "Attachment"`, []string{`Note: The page started a download of "a b.zip", which was refused.`, `heading "Home"`}},
		{`button "Photo"`, []string{"Note: The page asked for a file."}},
		{`button "Permission"`, []string{"denied"}},
		{`link "Mail"`, []string{"Note: The page wanted to open mailto:ada@example.com, which is not allowed."}},
		{`button "Guard"`, nil},
	} {
		u.click(step.click)
		u.shows(step.want...)
		u.lacks("only a warning")
	}
	u.click(`button "Popup"`)
	u.must(u.b.WaitFor(t.Context(), anywhere, "popup null"))
	u.shows("Note: The page tried to open " + s.URL + "/app/ in a new tab without a click")
	u.open(s.URL + "/app/")
	u.shows("Note: The page asked whether to leave it. It was left.")
	u.read("")
	u.lacks("Note:", "Errors")
}

func TestTabs(t *testing.T) {
	t.Parallel()
	s := newSite(t, map[string]string{
		"/":        `<h1>First</h1><a href="/second" target="_blank">Second</a><button onclick="window.open('/closing')">Closing</button>`,
		"/second":  `<h1>Second</h1><a href="/third" target="_blank" rel="noopener">Third</a><a href="/">Same</a>`,
		"/third":   `<h1>Third</h1>`,
		"/closing": `<h1>Closing</h1><button onclick="window.close()">Close</button>`,
	})
	u := newUser(t)
	u.open(s.URL)
	u.click(`link "Second"`)
	u.shows("Note: A new tab opened. It is the current one now.", `heading "Second"`, s.URL+"/second")
	u.click(`link "Third"`)
	u.shows(`heading "Third"`)
	u.must(u.b.Back(t.Context(), anywhere))
	u.shows("Note: The tab was closed, because it has no page to go back to.", `heading "Second"`)
	u.click(`link "Same"`)
	u.shows(`heading "First"`)
	u.must(u.b.Back(t.Context(), anywhere))
	u.shows(`heading "Second"`)
	u.must(u.b.Back(t.Context(), anywhere))
	u.shows(`heading "First"`)
	u.click(`button "Closing"`)
	u.click(`button "Close"`)
	u.shows("Note: The tab was closed. The one before it is the current one now.", `heading "First"`)
	u.click(`link "Second"`)
	u.open(s.URL + "/third")
	if n := u.b.engine.count(); n != 1 {
		t.Errorf("%d tabs are open after Open, want 1", n)
	}
}

// TestLargePage reads a page to its end in parts.
func TestLargePage(t *testing.T) {
	t.Parallel()
	const rows = 1500
	s := newSite(t, map[string]string{
		"/": `<h1>People</h1><table id="t"></table><p id="end">The end</p><script>
for (let i = 1; i <= ` + fmt.Sprint(rows) + `; i++) t.insertRow().innerHTML = '<td>Person ' + i + '<td>Team<td><button onclick="this.textContent = \'Gone\'">Remove</button>';
</script>`,
		"/huge": `<table id="t"></table><p>The end</p><script>
t.innerHTML = Array.from({ length: 20000 }, (_, i) => '<tr><td>Line ' + i + '<td>Team').join('')</script>`,
	})
	u := newUser(t)
	v := u.open(s.URL)
	seen, calls := map[string]bool{}, 0
	for {
		if size := len(v.String()); size > maxView {
			t.Fatalf("a view has %d bytes", size)
		}
		for line := range strings.Lines(v.Outline) {
			if name, ok := strings.CutPrefix(strings.TrimSpace(line), `cell "Person `); ok {
				seen[name] = true
			}
		}
		_, rest, more := strings.Cut(v.Outline, "read with ref ")
		if !more {
			break
		}
		if calls++; calls > rows {
			t.Fatal("reading on does not come to an end")
		}
		ref, _, _ := strings.Cut(rest, ".")
		v = u.read(ref)
	}
	if len(seen) != rows {
		t.Errorf("saw %d of %d rows in %d calls", len(seen), rows, calls)
	}
	u.shows(`text "The end"`)

	u.must(u.b.Find(t.Context(), anywhere, "person 1234"))
	u.shows(`cell "Person 1234" [`)
	u.read(u.ref(`cell "Person 1234"`))
	u.click(`button "Remove"`)
	u.shows("The page is long, so only what changed is shown:", `button "Gone"`)
	if n := strings.Count(u.last.Outline, "\n"); n > 5 {
		t.Errorf("%d lines are shown for one change:\n%s", n, u.last)
	}
	u.must(u.b.Find(t.Context(), anywhere, "Remove"))
	u.shows(`near "Person 1`, "more lines contain it")
	u.must(u.b.Find(t.Context(), anywhere, "nobody"))
	u.shows(`Nothing on the page contains "nobody".`)

	start := time.Now()
	u.open(s.URL + "/huge")
	u.shows(`"Line 0" | "Team"`, "more lines did not fit")
	t.Logf("a page with 20000 rows took %s", time.Since(start))
	u.must(u.b.Find(t.Context(), anywhere, "Line 19999"))
	u.shows(`row "Line 19999" | "Team"`)
}
