package testutil

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// requireBrowser is the environment variable that makes a missing browser a failure.
const requireBrowser = "MUXON_REQUIRE_BROWSER"

// NeedBrowser skips a test where find knows no installed browser. Give it browser.Find.
// With MUXON_REQUIRE_BROWSER set the test fails instead.
func NeedBrowser(t testing.TB, find func(path string) (string, error)) {
	t.Helper()
	if _, err := find(""); err != nil {
		if os.Getenv(requireBrowser) != "" {
			t.Fatal(err)
		}
		t.Skipf("%v. Set %s=1 to make this a failure.", err, requireBrowser)
	}
}

// LivePage is a web page that calls home for as long as a browser shows it.
type LivePage struct {
	URL   string
	beats chan struct{}
}

// NewLivePage serves html as a [LivePage] on a server of its own.
func NewLivePage(t testing.TB, html string) *LivePage {
	t.Helper()
	p := &LivePage{beats: make(chan struct{}, 1)}
	mux := http.NewServeMux()
	mux.HandleFunc("/", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		// The pause leaves the browser time in which the page is quiet.
		_, _ = w.Write([]byte(html + "<script>setInterval(() => fetch('/beat'), 1200)</script>"))
	})
	mux.HandleFunc("/beat", func(http.ResponseWriter, *http.Request) {
		select {
		case p.beats <- struct{}{}:
		default:
		}
	})
	server := httptest.NewServer(mux)
	t.Cleanup(server.Close)
	p.URL = server.URL
	return p
}

// Shown reports whether a browser shows the page now. It waits a few seconds to be sure.
func (p *LivePage) Shown() bool {
	select {
	case <-p.beats:
	default:
	}
	select {
	case <-p.beats:
		return true
	case <-time.After(4 * time.Second):
		return false
	}
}

// TempFolder gives what a test starts a temporary folder of its own. The returned
// function names what is left in it.
func TempFolder(t *testing.T) (path string, left func() []string) {
	t.Helper()
	// The name of t.TempDir is too long for the sockets that a browser puts there.
	dir, err := os.MkdirTemp("", "muxon-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	// The first call makes the folder of the test's other temporary folders, not in dir.
	_ = t.TempDir()
	for _, name := range []string{"TMPDIR", "TMP", "TEMP"} {
		t.Setenv(name, dir)
	}
	return dir, func() []string {
		entries, err := os.ReadDir(dir)
		if err != nil {
			return []string{err.Error()}
		}
		names := make([]string, len(entries))
		for i, entry := range entries {
			names[i] = entry.Name()
		}
		return names
	}
}

// Ref returns the reference that a page has for something like `button "Send"` in the
// text of a tool result, or "" if it is not there.
func Ref(text, what string) string {
	_, rest, found := strings.Cut(text, what+" [")
	if !found {
		return ""
	}
	ref, _, _ := strings.Cut(rest, "]")
	return ref
}

// HomeWithoutBrowser gives a test its own settings folder, whose settings name a browser
// that is not installed. So nothing in the test starts one.
func HomeWithoutBrowser(t testing.TB) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[browser]\npath = \"no-such-browser\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
}
