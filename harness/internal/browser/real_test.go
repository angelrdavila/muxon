package browser

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

// requireBrowser is the environment variable that makes a missing browser a failure.
const requireBrowser = "MUXON_REQUIRE_BROWSER"

// TestMain gives the browsers a temporary folder of their own and fails when anything is
// left in it.
func TestMain(m *testing.M) { os.Exit(run(m)) }

func run(m *testing.M) int {
	temp, err := os.MkdirTemp("", "muxon-test-")
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	defer func() { _ = os.RemoveAll(temp) }()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		if err := os.Setenv(name, temp); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
	}
	code := m.Run()
	left, err := os.ReadDir(temp)
	if err != nil || len(left) > 0 {
		fmt.Fprintln(os.Stderr, "left behind in the temporary folder:", left, err)
		return cmp.Or(code, 1)
	}
	return code
}

// newBrowser returns the installed browser, which has to end without a trace.
func newBrowser(t *testing.T, args ...string) *Browser {
	t.Helper()
	if _, err := Find(""); err != nil {
		if os.Getenv(requireBrowser) != "" {
			t.Fatal(err)
		}
		t.Skipf("%v. Set %s=1 to make this a failure.", err, requireBrowser)
	}
	b := New(Options{Args: args})
	closeAfter(t, b)
	return b
}

func closeAfter(t *testing.T, b *Browser) {
	t.Helper()
	t.Cleanup(func() {
		b.mu.Lock()
		e := b.engine
		b.mu.Unlock()
		if err := b.Close(); err != nil {
			t.Error("close:", err)
		}
		if e != nil {
			checkGone(t, e)
		}
	})
}

// checkGone fails when something of a browser is left.
func checkGone(t *testing.T, e *engine) {
	t.Helper()
	select {
	case <-e.ended:
	case <-time.After(10 * time.Second):
		t.Fatal("the browser did not end")
	}
	if _, err := os.Stat(e.profile); !errors.Is(err, os.ErrNotExist) {
		t.Errorf("the profile %s is still there (%v)", e.profile, err)
	}
	checkNoProcess(t, e.process)
}

// site is a web site for a test.
type site struct {
	*httptest.Server
	mux         *http.ServeMux
	mu          sync.Mutex
	hits        []string
	connections int
}

func newSite(t *testing.T, pages map[string]string) *site {
	t.Helper()
	s := &site{mux: http.NewServeMux()}
	for path, content := range pages {
		s.page(path, content)
	}
	s.Server = httptest.NewUnstartedServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		s.hits = append(s.hits, r.Method+" "+r.URL.RequestURI())
		s.mu.Unlock()
		s.mux.ServeHTTP(w, r)
	}))
	s.Config.ConnState = func(_ net.Conn, state http.ConnState) {
		if state == http.StateNew {
			s.mu.Lock()
			s.connections++
			s.mu.Unlock()
		}
	}
	s.Start()
	t.Cleanup(func() {
		s.CloseClientConnections()
		s.Close()
	})
	return s
}

func (s *site) page(path, content string) {
	if path == "/" {
		path = "/{$}"
	}
	s.mux.HandleFunc(path, func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_, _ = io.WriteString(w, content)
	})
}

// seen returns the requests that reached the site, and how many connections.
func (s *site) seen() ([]string, int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.hits), s.connections
}

// asker answers for the user.
type asker struct {
	mu    sync.Mutex
	asked []string
	// no is the answer for a site. A site without one is allowed.
	no map[string]error
	// before is called with each question.
	before func(security.Address)
}

func (q *asker) approve(_ context.Context, address security.Address) error {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.asked = append(q.asked, address.String())
	if q.before != nil {
		q.before(address)
	}
	return q.no[address.Site()]
}

func (q *asker) take() []string {
	q.mu.Lock()
	defer q.mu.Unlock()
	asked := q.asked
	q.asked = nil
	return asked
}

func anywhere(context.Context, security.Address) error { return nil }

func address(t *testing.T, raw string) security.Address {
	t.Helper()
	a, err := security.ParseAddress(raw)
	if err != nil {
		t.Fatalf("%s: %v", raw, err)
	}
	return a
}

// user calls the browser and fails the test when a call fails.
type user struct {
	*testing.T
	b       *Browser
	approve Approve
	last    View
}

func newUser(t *testing.T, args ...string) *user {
	t.Helper()
	return &user{T: t, b: newBrowser(t, args...), approve: anywhere}
}

func (u *user) must(v View, err error) View {
	u.Helper()
	if err != nil {
		u.Fatalf("%v\nThe last view was:\n%s", err, u.last)
	}
	u.last = v
	return v
}

func (u *user) open(url string) View {
	u.Helper()
	return u.must(u.b.Open(u.Context(), u.approve, address(u.T, url)))
}

func (u *user) read(ref string) View {
	u.Helper()
	return u.must(u.b.Read(u.Context(), u.approve, ref))
}

func (u *user) click(what string) View {
	u.Helper()
	return u.must(u.b.Click(u.Context(), u.approve, u.ref(what)))
}

func (u *user) typeIn(what, text, key string) View {
	u.Helper()
	return u.must(u.b.Type(u.Context(), u.approve, u.ref(what), text, key))
}

// ref returns the reference that the last view shows for something like `button "Send"`.
func (u *user) ref(what string) string {
	u.Helper()
	found := regexp.MustCompile(`(?m)^ *` + regexp.QuoteMeta(what) + ` \[(e\d+)\]`).FindStringSubmatch(u.last.Outline)
	if found == nil {
		u.Fatalf("the page does not show %s with a reference:\n%s", what, u.last)
	}
	return found[1]
}

func (u *user) shows(wanted ...string) {
	u.Helper()
	for _, w := range wanted {
		if !strings.Contains(u.last.String(), w) {
			u.Errorf("the view does not show %s:\n%s", w, u.last)
		}
	}
}

func (u *user) lacks(unwanted ...string) {
	u.Helper()
	for _, w := range unwanted {
		if strings.Contains(u.last.String(), w) {
			u.Errorf("the view shows %s:\n%s", w, u.last)
		}
	}
}

// fails checks that a call failed and why.
func (u *user) fails(err error, wanted string) {
	u.Helper()
	if err == nil || !strings.Contains(err.Error(), wanted) {
		u.Errorf("got the error %v, want one with %q", err, wanted)
	}
}
