package browser

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

var errNo = errors.New("the user said no")

// TestEveryWayToAnotherSiteIsAsked tries each way that leads a page to another site, once
// with no and once with yes.
func TestEveryWayToAnotherSiteIsAsked(t *testing.T) {
	t.Parallel()
	ways := map[string]string{
		"link":          `<a href="SITE/new">Go</a>`,
		"get form":      `<form action="SITE/new"><button>Go</button></form>`,
		"post form":     `<form method="post" action="SITE/new"><input name="secret" value="1"><button>Go</button></form>`,
		"script":        `<button onclick="location = 'SITE/new'">Go</button>`,
		"late script":   `<button onclick="setTimeout(() => location.replace('SITE/new'), 300)">Go</button>`,
		"redirect":      `<a href="/redirect">Go</a>`,
		"two redirects": `<a href="/first">Go</a>`,
		"refresh":       `<a href="/refresh">Go</a>`,
		"new tab":       `<a href="SITE/new" target="_blank">Go</a>`,
		"opener":        `<a href="SITE/new" target="_blank" rel="opener">Go</a>`,
		"window.open":   `<button onclick="window.open('SITE/new')">Go</button>`,
		"named window":  `<button onclick="window.open('', 'w').location = 'SITE/new'">Go</button>`,
		"from a frame":  `<iframe srcdoc="<a href='SITE/new' target='_top'>Go</a>"></iframe>`,
	}
	for way, content := range ways {
		t.Run(way, func(t *testing.T) {
			t.Parallel()
			other := newSite(t, map[string]string{"/new": `<h1>New place</h1>`})
			home := newSite(t, map[string]string{
				"/":        `<h1>Home</h1>` + strings.ReplaceAll(content, "SITE", other.URL),
				"/refresh": `<meta http-equiv="refresh" content="0; url=` + other.URL + `/new">`,
			})
			home.mux.Handle("/redirect", http.RedirectHandler(other.URL+"/new", http.StatusFound))
			home.mux.Handle("/first", http.RedirectHandler("/redirect", http.StatusTemporaryRedirect))
			u := newUser(t)
			q := &asker{no: map[string]error{other.URL: errNo}}
			q.before = func(to security.Address) {
				time.Sleep(200 * time.Millisecond)
				if hits, connections := other.seen(); to.Site() == other.URL && connections > 0 {
					t.Errorf("before the answer the site had %d connections and the requests %v", connections, hits)
				}
			}
			u.approve = q.approve
			u.open(home.URL)
			q.take()

			u.clickGo()
			asked := q.take()
			if len(asked) != 1 || !strings.HasPrefix(asked[0], other.URL+"/new") {
				t.Fatalf("asked about %v, want %s/new\n%s", asked, other.URL, u.last)
			}
			if !errors.Is(u.last.Refused, errNo) {
				t.Errorf("Refused is %v", u.last.Refused)
			}
			u.shows("Note: The page wanted to go to " + other.URL + "/new")
			u.lacks("New place")
			if hits, connections := other.seen(); connections > 0 {
				t.Errorf("the site that was refused had %d connections and the requests %v", connections, hits)
			}

			q.no = nil
			u.open(home.URL)
			q.take()
			u.clickGo()
			u.shows("New place", other.URL+"/new")
			if asked := q.take(); len(asked) != 1 {
				t.Errorf("asked about %v, want one question", asked)
			}
		})
	}
}

func (u *user) clickGo() {
	u.Helper()
	what := `link "Go"`
	if strings.Contains(u.last.Outline, `button "Go"`) {
		what = `button "Go"`
	}
	u.click(what)
	// A page may go on a moment after it was quiet.
	if u.last.Refused == nil && !strings.Contains(u.last.Outline, "New place") {
		refused := u.read("").Refused
		u.last.Refused = refused
	}
}

// TestTabFromAFrameOfAnotherSite opens a tab from a frame that has a process of its own.
func TestTabFromAFrameOfAnotherSite(t *testing.T) {
	t.Parallel()
	other := newSite(t, map[string]string{"/new": `<h1>New place</h1>`})
	framed := newSite(t, map[string]string{"/": `<a href="` + other.URL + `/new" target="_blank">Link</a>
<button onclick="window.open('` + other.URL + `/new')">Script</button>`})
	home := newSite(t, map[string]string{"/": `<iframe src="` + strings.Replace(framed.URL, "127.0.0.1", "localhost", 1) + `"></iframe>`})
	for _, what := range []string{`link "Link"`, `button "Script"`} {
		u := newUser(t)
		q := &asker{no: map[string]error{other.URL: errNo}}
		u.approve = q.approve
		u.open(home.URL)
		u.click(what)
		if !errors.Is(u.last.Refused, errNo) {
			t.Errorf("%s: Refused is %v\n%s", what, u.last.Refused, u.last)
		}
		if _, connections := other.seen(); connections > 0 {
			t.Errorf("%s: the site that was refused had %d connections", what, connections)
		}
	}
}

func TestOpenAsksForEachSite(t *testing.T) {
	t.Parallel()
	other := newSite(t, map[string]string{"/": `<h1>Other</h1>`})
	home := newSite(t, map[string]string{"/": `<h1>Home</h1>`, "/more": `<h1>More</h1>`})
	home.mux.Handle("/away", http.RedirectHandler(other.URL, http.StatusFound))
	u := newUser(t)
	q := &asker{no: map[string]error{home.URL: errNo}}
	u.approve = q.approve
	_, err := u.b.Open(t.Context(), u.approve, address(t, home.URL))
	if !errors.Is(err, errNo) || u.b.engine != nil {
		t.Errorf("got %v and the browser %v, want a refusal before the browser starts", err, u.b.engine)
	}
	_, err = u.b.Open(t.Context(), nil, address(t, home.URL))
	u.fails(err, "nobody can allow another site")
	q.no = map[string]error{other.URL: errNo}
	u.open(home.URL)
	u.open(home.URL + "/more")
	if asked := q.take(); !slices.Equal(asked, []string{home.URL, home.URL}) {
		t.Errorf("asked about %v, want the site once for each of the first two calls", asked)
	}
	_, err = u.b.Open(t.Context(), u.approve, address(t, home.URL+"/away"))
	if !errors.Is(err, errNo) {
		t.Errorf("got %v for a redirect to a site that was refused", err)
	}
	if hits, _ := other.seen(); len(hits) > 0 {
		t.Errorf("the site that was refused got %v", hits)
	}
	u.read("")
	u.shows(`heading "More"`)
	q.no = nil
	u.open(home.URL + "/away")
	u.shows(`heading "Other"`)
	q.take()

	q.no = map[string]error{home.URL: errNo}
	u.must(u.b.Back(t.Context(), u.approve))
	u.shows(`heading "Other"`, "which was not allowed")
	if asked := q.take(); !slices.Equal(asked, []string{home.URL + "/more"}) {
		t.Errorf("asked about %v when it went back", asked)
	}
}

// TestSiteIsAskedInTheNextCall lets a page leave while nobody calls.
func TestSiteIsAskedInTheNextCall(t *testing.T) {
	t.Parallel()
	other := newSite(t, map[string]string{"/": `<h1>Other</h1>`})
	home := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	u := newUser(t)
	q := &asker{}
	u.approve = q.approve
	u.open(home.URL)
	q.take()
	runScript(t, u.b, "location = '"+other.URL+"'")
	time.Sleep(300 * time.Millisecond)
	if _, connections := other.seen(); connections > 0 {
		t.Error("the page went to another site between two calls")
	}
	u.read("")
	u.shows(`heading "Other"`)
	if asked := q.take(); !slices.Equal(asked, []string{other.URL + "/"}) {
		t.Errorf("asked about %v", asked)
	}
}

// TestServiceWorkerDoesNotAnswerForItsSite comes back to a site that has a service worker,
// which could answer without the network.
func TestServiceWorkerDoesNotAnswerForItsSite(t *testing.T) {
	t.Parallel()
	other := newSite(t, map[string]string{"/": `<h1>Other</h1>`})
	home := newSite(t, map[string]string{"/": `<h1>Home</h1><p id="state">waiting</p><script>
navigator.serviceWorker.register('/worker.js');
navigator.serviceWorker.ready.then(() => { state.textContent = 'worker is ready'; });
</script>`})
	home.mux.HandleFunc("/worker.js", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/javascript")
		_, _ = w.Write([]byte(`onactivate = (e) => e.waitUntil(clients.claim());
onfetch = (e) => e.respondWith(new Response('<h1>From the worker</h1>', { headers: { 'Content-Type': 'text/html' } }));`))
	})
	u := newUser(t)
	q := &asker{}
	u.approve = q.approve
	u.open(home.URL)
	u.must(u.b.WaitFor(t.Context(), u.approve, "worker is ready"))
	u.shows("worker is ready")
	u.open(home.URL)
	u.shows("From the worker")
	u.open(other.URL)
	q.take()
	q.no = map[string]error{home.URL: errNo}
	runScript(t, u.b, "location = '"+home.URL+"'")
	time.Sleep(300 * time.Millisecond)
	u.read("")
	u.shows(`heading "Other"`, "which was not allowed")
	if asked := q.take(); !slices.Equal(asked, []string{home.URL + "/"}) {
		t.Errorf("asked about %v", asked)
	}
}

func TestLinkLocalAddressesAreRefused(t *testing.T) {
	t.Parallel()
	home := newSite(t, map[string]string{"/": `<a href="http://169.254.169.254/latest/">Four</a><a href="http://[fe80::1]/">Six</a>
<a href="http://2852039166/">Number</a><img src="http://169.254.169.254/x.png"><img src="http://[fe90::1]/y.png"><img src="http://[::ffff:a9fe:a9fe]/z.png">`})
	u := newUser(t)
	q := &asker{}
	u.approve = q.approve
	u.open(home.URL)
	for _, image := range []string{"http://169.254.169.254/x.png", "/y.png", "/z.png"} {
		u.shows(image + " failed: net::ERR_NAME_NOT_RESOLVED")
	}
	q.take()
	for _, link := range []string{"Four", "Six", "Number"} {
		u.click(`link "` + link + `"`)
		if u.last.Refused == nil || !strings.Contains(u.last.Refused.Error(), "link-local") {
			t.Errorf("%s: Refused is %v\n%s", link, u.last.Refused, u.last)
		}
	}
	if asked := q.take(); len(asked) > 0 {
		t.Errorf("asked about %v", asked)
	}
}

func TestOutside(t *testing.T) {
	t.Parallel()
	home := newSite(t, map[string]string{
		"/": `<h1>Home</h1>`, "/late": `<h1>Late</h1><script>
setTimeout(() => fetch('http://elsewhere.test:' + location.port + '/data', { mode: 'no-cors' }), 100)</script>`,
		"/framed": `<h1>Framed</h1><iframe srcdoc="<img src='http://elsewhere.test:PORT/a.png'>"></iframe>`,
		"/socket": `<h1>Socket</h1><script>new WebSocket('ws://elsewhere.test:' + location.port)</script>`,
	})
	port := home.URL[strings.LastIndex(home.URL, ":")+1:]
	u := newUser(t, "--host-resolver-rules=MAP elsewhere.test 127.0.0.1")
	check := func(want ...string) {
		t.Helper()
		if !slices.Equal(u.last.Outside, want) {
			t.Errorf("%s: Outside is %v, want %v", u.last.URL, u.last.Outside, want)
		}
	}
	u.open(home.URL)
	check()
	u.open("http://app.localhost:" + port)
	check()
	elsewhere := "http://elsewhere.test:" + port
	for _, path := range []string{"/late", "/socket"} {
		u.open(home.URL + path)
		check(elsewhere)
		u.read("")
		check(elsewhere)
		u.open(home.URL)
		check()
	}
	u.open(elsewhere)
	check(elsewhere)

	// Windows asks the user to allow each new build of a program that listens beyond this computer.
	if runtime.GOOS == "windows" && os.Getenv("CI") == "" {
		t.Log("the address in the network was not tried, because Windows would ask about it: set CI=1 to try it")
		return
	}
	addr := ownAddress()
	if addr == "" {
		t.Log("this computer has no address in a network, so none was tried")
		return
	}
	listener, err := net.Listen("tcp", net.JoinHostPort(addr, "0"))
	if err != nil {
		t.Skip(err)
	}
	lan := &httptest.Server{Listener: listener, Config: &http.Server{Handler: home.mux, ReadHeaderTimeout: time.Minute}}
	lan.Start()
	defer lan.Close()
	u.open(lan.URL)
	check(lan.URL)
}

// ownAddress returns the address that this computer has in its network. No packet is sent.
func ownAddress() string {
	conn, err := net.Dial("udp4", "192.0.2.1:9")
	if err != nil {
		return ""
	}
	defer func() { _ = conn.Close() }()
	host, _, err := net.SplitHostPort(conn.LocalAddr().String())
	if err != nil || strings.HasPrefix(host, "127.") {
		return ""
	}
	return host
}

func TestOutsideIsNotedByRealAddress(t *testing.T) {
	for _, tc := range []struct {
		url, remote string
		outside     []string
		refused     bool
	}{
		{url: "http://localhost:3000/", remote: "127.0.0.1"},
		{url: "http://localhost:3000/", remote: "[::1]"},
		{url: "http://localhost:3000/", remote: "::ffff:127.0.0.1"},
		{url: "http://[::1]:3000/", remote: "[::1]"},
		{url: "http://localhost:3000/", remote: "203.0.113.5", outside: []string{"http://localhost:3000"}},
		{url: "https://example.com/x", remote: "2001:db8::1", outside: []string{"https://example.com"}},
		{url: "http://name.invalid/", remote: "127.0.0.1", outside: []string{"http://name.invalid"}},
		{url: "http://name.invalid/", remote: "", outside: []string{"http://name.invalid"}},
		{url: "http://example.com/", remote: "169.254.169.254", refused: true},
		{url: "http://example.com/", remote: "[fe80::1]", refused: true},
	} {
		e := &engine{}
		if err := e.outside.add(tc.url, tc.remote); (err != nil) != tc.refused {
			t.Errorf("%s from %q: %v", tc.url, tc.remote, err)
		}
		if got := e.elsewhere(context.Background()); !slices.Equal(got, tc.outside) {
			t.Errorf("%s from %q: outside is %v, want %v", tc.url, tc.remote, got, tc.outside)
		}
	}
}

func TestSiteOf(t *testing.T) {
	for address, want := range map[string]string{
		"http://LocalHost:80/x":                             "http://localhost",
		"https://example.com:8443/x?y#z":                    "https://example.com:8443",
		"blob:http://localhost:3000/1-2":                    "http://localhost:3000",
		"about:blank":                                       "",
		"chrome-error://chromewebdata/":                     "",
		"data:text/html,x":                                  "",
		"https://example.com/" + strings.Repeat("a", 10000): "https://example.com",
	} {
		if got := siteOf(address); got != want {
			t.Errorf("siteOf(%.40s) = %q, want %q", address, got, want)
		}
	}
}
