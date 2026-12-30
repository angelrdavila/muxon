package preview

import (
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

const simplePage = "<!doctype html><title>Page</title><link rel=stylesheet href=style.css>"

// workspace returns a folder with files, and a server for it that ends with the test.
func workspace(t *testing.T, files map[string]string) (string, *Server) {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		write(t, root, name, content)
	}
	server := New(root, security.NewPolicy())
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	})
	return root, server
}

func write(t *testing.T, root, name, content string) {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// replace puts a new file in the place of name, as editors and muxon's own tools do.
// Windows refuses that for the moment in which the server still has the old one open.
func replace(t *testing.T, root, name, content string) {
	t.Helper()
	write(t, root, name+".new", content)
	file := filepath.Join(root, filepath.FromSlash(name))
	var err error
	for range 50 {
		if err = os.Rename(file+".new", file); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatal(err)
}

func link(t *testing.T, root, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), filepath.Join(root, filepath.FromSlash(name))); err != nil {
		if runtime.GOOS == "windows" {
			t.Skip("this user may not make links:", err)
		}
		t.Fatal(err)
	}
}

func open(t *testing.T, server *Server, name string) string {
	t.Helper()
	address, err := server.Open(name)
	if err != nil {
		t.Fatalf("Open(%q): %v", name, err)
	}
	return address
}

type answer struct {
	status int
	header http.Header
	body   string
}

// ask sends one request as it is, without following where the answer leads.
func ask(t *testing.T, method, address string, change func(*http.Request)) answer {
	t.Helper()
	request, err := http.NewRequest(method, address, nil)
	if err != nil {
		t.Fatal(err)
	}
	if change != nil {
		change(request)
	}
	transport := &http.Transport{DisableKeepAlives: true}
	response, err := transport.RoundTrip(request)
	if err != nil {
		t.Fatalf("%s %s: %v", method, address, err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return answer{response.StatusCode, response.Header, string(body)}
}

func get(t *testing.T, address string) answer {
	t.Helper()
	return ask(t, http.MethodGet, address, nil)
}

var (
	startOf   = regexp.MustCompile(`start = ("[^"]*")`)
	versionOf = regexp.MustCompile(`let version = *([0-9]+)`)
)

// browser stands for the frame page in a browser: it loads the page and what the page
// uses, and then asks for changes.
type browser struct {
	t       *testing.T
	address string
	start   string
	uses    []string
	version int
}

// browse opens an address the way a browser does.
func browse(t *testing.T, address string, uses ...string) *browser {
	t.Helper()
	frame := get(t, address)
	start, version := startOf.FindStringSubmatch(frame.body), versionOf.FindStringSubmatch(frame.body)
	if frame.status != http.StatusOK || start == nil || version == nil {
		t.Fatalf("no frame page at %s: %d %s", address, frame.status, frame.body)
	}
	b := &browser{t: t, address: address, uses: uses}
	if err := json.Unmarshal([]byte(start[1]), &b.start); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(version[1]), &b.version); err != nil {
		t.Fatal(err)
	}
	b.load()
	return b
}

func (b *browser) load() answer {
	b.t.Helper()
	page := get(b.t, b.start)
	for _, name := range b.uses {
		get(b.t, b.address+"files/"+name)
	}
	return page
}

// hasToLoad asks once whether the page has to load again.
func (b *browser) hasToLoad() bool {
	b.t.Helper()
	var now changes
	if err := json.Unmarshal([]byte(get(b.t, b.address+"changes").body), &now); err != nil {
		b.t.Fatal(err)
	}
	changed := now.Version != b.version
	b.version = now.Version
	return changed
}

func TestOpenShowsUnlikePages(t *testing.T) {
	bare := "<h1>No doctype</h1>"
	root, server := workspace(t, map[string]string{
		".muxon/mockups/settings/index.html":    simplePage,
		"docs/Büro läuft/Übersicht 100% #1.htm": bare,
	})
	settings := open(t, server, ".muxon/mockups/settings")
	other := open(t, server, "docs/Büro läuft/Übersicht 100% #1.htm")
	if settings == other {
		t.Errorf("two pages have the address %s", settings)
	}
	for _, same := range []string{".muxon/mockups/settings/index.html", "./.muxon//mockups/x/../settings/"} {
		if again := open(t, server, same); again != settings {
			t.Errorf("Open(%q) = %s, want %s", same, again, settings)
		}
	}
	if page := browse(t, settings).load(); page.status != http.StatusOK || !strings.HasSuffix(page.body, "<title>Page</title><link rel=stylesheet href=style.css>") {
		t.Errorf("settings page: %d %q", page.status, page.body)
	}
	if page := browse(t, other).load(); page.status != http.StatusOK || !strings.HasSuffix(page.body, bare) {
		t.Errorf("page with an unusual name: %d %q", page.status, page.body)
	}
	if left, _ := os.ReadFile(filepath.Join(root, ".muxon", "mockups", "settings", "index.html")); string(left) != simplePage {
		t.Errorf("the file was changed to %q", left)
	}
}

func TestAddressIsLocalAndHardToGuess(t *testing.T) {
	_, server := workspace(t, map[string]string{"index.html": simplePage})
	address, err := url.Parse(open(t, server, "."))
	if err != nil {
		t.Fatal(err)
	}
	if address.Hostname() != "127.0.0.1" {
		t.Errorf("the server listens on %s", address.Host)
	}
	if token := strings.Trim(address.Path, "/"); len(token) < 26 {
		t.Errorf("the secret part of the address is %q", token)
	}
}

func TestPageGetsItsOwnFiles(t *testing.T) {
	files := map[string]string{
		"style.css": "body{}", "app.js": "let a", "module.mjs": "export {}", "data.json": "{}",
		"images/logo.svg": "<svg/>", "images/Größe 2.png": "\x89PNG\r\n\x1a\n", "fonts/face.woff2": "wOF2",
		"notes.unheardof": "plain words", "other.html": "<p>other", "sub/index.html": "<p>sub",
	}
	types := map[string]string{
		"style.css": "text/css", "app.js": "text/javascript", "module.mjs": "text/javascript", "data.json": "application/json",
		"images/logo.svg": "image/svg+xml", "images/Größe 2.png": "image/png", "notes.unheardof": "text/plain", "other.html": "text/html", "sub/": "text/html",
	}
	all := map[string]string{"mock/index.html": simplePage}
	for name, content := range files {
		all["mock/"+name] = content
	}
	_, server := workspace(t, all)
	address := open(t, server, "mock") + "files/"
	files["sub/"] = files["sub/index.html"]
	for name, content := range files {
		got := get(t, address+escaped(name))
		if got.status != http.StatusOK || !strings.HasSuffix(got.body, content) {
			t.Errorf("%s: %d %q, want %q", name, got.status, got.body, content)
		}
		if kind := got.header.Get("Content-Type"); !strings.HasPrefix(kind, types[name]) {
			t.Errorf("%s has the type %q, want %q", name, kind, types[name])
		}
		if origin := got.header.Get("Access-Control-Allow-Origin"); origin != "null" {
			t.Errorf("%s allows the origin %q, and a page without an origin can't load it", name, origin)
		}
	}
	if got := get(t, address+"sub"); got.status != http.StatusFound || !strings.HasSuffix(got.header.Get("Location"), "/files/sub/") {
		t.Errorf("a folder without a slash: %d to %q", got.status, got.header.Get("Location"))
	}
	part := ask(t, http.MethodGet, address+"app.js", func(r *http.Request) { r.Header.Set("Range", "bytes=0-2") })
	if part.status != http.StatusPartialContent || part.body != "let" {
		t.Errorf("a part of a file: %d %q", part.status, part.body)
	}
	if head := ask(t, http.MethodHead, address+"index.html", nil); head.status != http.StatusOK || head.body != "" {
		t.Errorf("HEAD: %d %q", head.status, head.body)
	}
}

func TestOpenRefuses(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "page.html", simplePage)
	root, server := workspace(t, map[string]string{
		"notes.txt": "<!doctype html>", "words": "just words", "empty/readme.md": "", "a/page.html": simplePage,
		".ssh/index.html": simplePage, "private/index.html": simplePage,
	})
	server.policy.WithDenyRead([]string{"private/*"})
	for name, want := range map[string]string{
		"":                               "relative to the workspace",
		"..":                             "relative to the workspace",
		"../page.html":                   "relative to the workspace",
		"a/../../page.html":              "relative to the workspace",
		filepath.Join(root, "a"):         "relative to the workspace",
		"gone.html":                      "does not exist",
		"empty":                          "does not exist",
		"a/page.html/index.html":         "",
		"notes.txt":                      "not an HTML or Markdown file, but text/plain",
		"words":                          "not an HTML or Markdown file, but text/plain",
		".ssh":                           security.DenyReadMessage,
		"private/index.html":             security.DenyReadMessage,
		".ssh/no-hint-that-it-is-absent": security.DenyReadMessage,
	} {
		address, err := server.Open(name)
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("Open(%q) = %q, %v, want an error with %q", name, address, err, want)
		}
	}
	if server.server != nil {
		t.Error("the server listens without a page to show")
	}

	link(t, root, filepath.Join(outside, "page.html"), "outside.html")
	link(t, root, outside, "elsewhere")
	link(t, root, "../a/page.html", "empty/upwards.html")
	link(t, root, ".ssh", "harmless")
	for name, want := range map[string]error{
		"outside.html": errOutside, "elsewhere/page.html": errOutside, "empty/upwards.html": errOutside, "harmless": errSecret,
	} {
		if address, err := server.Open(name); err == nil || !strings.Contains(err.Error(), want.Error()) {
			t.Errorf("Open(%q) = %q, %v, want %v", name, address, err, want)
		}
	}
}

func TestOnlyTheFolderIsServed(t *testing.T) {
	const secret = "TOP-SECRET"
	root, server := workspace(t, map[string]string{
		"mock/index.html": simplePage, "mock/.env": secret, "mock/deep/server.key": secret, "mock/own.css": "own",
		"beside.css": secret, "mocks/similar.css": secret,
	})
	address := open(t, server, "mock") + "files/"
	refused := func(path string) {
		t.Helper()
		if got := get(t, address+path); got.status == http.StatusOK || strings.Contains(got.body, secret) {
			t.Errorf("%s: %d %q", path, got.status, got.body)
		}
	}
	for _, path := range []string{
		"../beside.css", "%2e%2e/beside.css", "..%2fbeside.css", "..%5cbeside.css", "deep/../../beside.css", "../mocks/similar.css",
		"/beside.css", escaped(filepath.ToSlash(root) + "/beside.css"), ".//own.css", "own.css%00",
		".env", ".ENV", ".Env", ".env.", ".env%20", ".env::$DATA", "deep/server.key", "deep/SERVER.KEY", "deep/", "deep",
	} {
		refused(path)
	}

	link(t, root, "../beside.css", "mock/up.css")
	link(t, root, "..", "mock/parent")
	link(t, root, ".env", "mock/plain.txt")
	link(t, root, "own.css", "mock/again.css")
	link(t, root, "round.css", "mock/round.css")
	for _, path := range []string{"up.css", "parent/beside.css", "parent/mock/.env", "plain.txt", "round.css"} {
		refused(path)
	}
	if got := get(t, address+"again.css"); got.status != http.StatusOK || got.body != "own" {
		t.Errorf("a link that stays in the folder: %d %q", got.status, got.body)
	}
}

func TestFolderThatBecomesALinkIsNotFollowedOut(t *testing.T) {
	outside := t.TempDir()
	write(t, outside, "index.html", "TOP-SECRET")
	root, server := workspace(t, map[string]string{"mock/index.html": simplePage})
	address := open(t, server, "mock")
	if err := os.Rename(filepath.Join(root, "mock"), filepath.Join(root, "old")); err != nil {
		t.Fatal(err)
	}
	link(t, root, outside, "mock")
	if got := get(t, address+"files/index.html"); got.status != http.StatusForbidden || strings.Contains(got.body, "TOP-SECRET") {
		t.Errorf("a file outside: %d %q", got.status, got.body)
	}
}

// TestSpellingOfASecretFile covers file systems that find a file under other names than its
// own. The name of the folder decides, so a system that tells the names apart passes too.
func TestSpellingOfASecretFile(t *testing.T) {
	root, server := workspace(t, map[string]string{"mock/index.html": simplePage, "mock/Private/Übung.css": "TOP-SECRET", "mock/Public/Übung.css": "fine"})
	server.policy.WithDenyRead([]string{"mock/Private/*"})
	address := open(t, server, "mock") + "files/"
	for _, name := range []string{"Private/Übung.css", "private/übung.css", "PRIVATE/U\u0308bung.css"} {
		if got := get(t, address+escaped(name)); strings.Contains(got.body, "TOP-SECRET") {
			t.Errorf("%q was served", name)
		}
	}
	for _, name := range []string{"Public/Übung.css", "public/übung.css"} {
		_, err := os.Stat(filepath.Join(root, "mock", filepath.FromSlash(name)))
		if got := get(t, address+escaped(name)); (got.body == "fine") != (err == nil) {
			t.Errorf("%q: %d %q, and the system says %v", name, got.status, got.body, err)
		}
	}
}

func TestWhoDoesNotKnowTheAddressGetsNothing(t *testing.T) {
	_, server := workspace(t, map[string]string{"index.html": simplePage})
	address := open(t, server, "index.html")
	base := address[:strings.Index(address, "/")] + "//" + server.host
	nothing := func(what string, got answer, status int) {
		t.Helper()
		if got.status != status || got.body != "" {
			t.Errorf("%s: %d %q, want %d and nothing", what, got.status, got.body, status)
		}
	}
	for _, host := range []string{"evil.example", "localhost", "127.0.0.1", "evil.example" + server.host[strings.Index(server.host, ":"):]} {
		for _, path := range []string{"", "files/index.html", "changes", "page.js"} {
			nothing("Host "+host+" "+path, ask(t, http.MethodGet, address+path, func(r *http.Request) { r.Host = host }), http.StatusNotFound)
		}
	}
	for _, path := range []string{"/", "/files/index.html", "/index.html", "/" + strings.Repeat("A", 26) + "/", "//", "/changes"} {
		nothing("path "+path, get(t, base+path), http.StatusNotFound)
	}
	nothing("another path below the address", get(t, address+"index.html"), http.StatusNotFound)
	for _, method := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodOptions, "UNHEARDOF"} {
		for _, path := range []string{"", "files/index.html", "changes"} {
			nothing(method, ask(t, method, address+path, nil), http.StatusMethodNotAllowed)
		}
	}
}

// directives returns a Content Security Policy by the names of its parts.
func directives(header http.Header) map[string][]string {
	found := map[string][]string{}
	for part := range strings.SplitSeq(header.Get("Content-Security-Policy"), ";") {
		words := strings.Fields(part)
		found[words[0]] = words[1:]
	}
	return found
}

func TestPageIsKeptToItself(t *testing.T) {
	_, server := workspace(t, map[string]string{"mock/index.html": simplePage, "mock/picture.svg": "<svg/>"})
	address := open(t, server, "mock")
	files := address + "files/"
	for _, path := range []string{"index.html", "picture.svg", "gone.html", ".env"} {
		got := get(t, files+path)
		policy := directives(got.header)
		if want := []string{"allow-scripts", "allow-forms", "allow-modals"}; !slices.Equal(policy["sandbox"], want) {
			t.Errorf("%s may %v, want %v", path, policy["sandbox"], want)
		}
		for _, name := range []string{"default-src", "script-src", "frame-src", "base-uri", "form-action"} {
			if len(policy[name]) == 0 {
				t.Errorf("%s has no %s", path, name)
			}
			for _, source := range policy[name] {
				own := source == files || source == address+"page.js" || slices.Contains([]string{"data:", "blob:", "'unsafe-inline'", "'unsafe-eval'"}, source)
				if !own {
					t.Errorf("%s: %s allows %s", path, name, source)
				}
			}
		}
		if len(got.header["Set-Cookie"]) > 0 || got.header.Get("Referrer-Policy") != "no-referrer" || got.header.Get("Cache-Control") != "no-store" {
			t.Errorf("%s has the headers %v", path, got.header)
		}
	}

	frame := get(t, address)
	if policy := directives(frame.header); !slices.Equal(policy["frame-src"], []string{files}) || !slices.Equal(policy["default-src"], []string{"'none'"}) {
		t.Errorf("the page can leave the frame: %v", policy)
	}
	if !strings.Contains(frame.body, `sandbox="allow-scripts allow-forms allow-modals"`) {
		t.Error("the frame has no sandbox")
	}

	alone := ask(t, http.MethodGet, files+"index.html", func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "document") })
	if alone.status != http.StatusFound || alone.header.Get("Location") != address {
		t.Errorf("a page without its frame: %d to %q, want %s", alone.status, alone.header.Get("Location"), address)
	}
}

func TestPageLoadsAgainWhenAFileChanges(t *testing.T) {
	root, server := workspace(t, map[string]string{"mock/index.html": simplePage, "mock/style.css": "a{}", "mock/unused.txt": "x", "beside.css": "x"})
	b := browse(t, open(t, server, "mock"), "style.css", "later.js")
	remove := func(name string) func() {
		return func() {
			if err := os.Remove(filepath.Join(root, filepath.FromSlash(name))); err != nil {
				t.Fatal(err)
			}
		}
	}
	at := func(name string, when time.Time) func() {
		return func() {
			if err := os.Chtimes(filepath.Join(root, filepath.FromSlash(name)), when, when); err != nil {
				t.Fatal(err)
			}
		}
	}
	for _, step := range []struct {
		name string
		do   func()
		want bool
	}{
		{"nothing", func() {}, false},
		{"a style is written", func() { write(t, root, "mock/style.css", "a{color:red}") }, true},
		{"a style is replaced", func() { replace(t, root, "mock/style.css", "a{color:blue}") }, true},
		{"a style gets an older time and keeps its size", at("mock/style.css", time.Unix(1_000_000_000, 0)), true},
		{"the page is written", func() { write(t, root, "mock/index.html", simplePage+"<p>new") }, true},
		{"the page is deleted", remove("mock/index.html"), true},
		{"the page is still gone", func() {}, false},
		{"the page comes back", func() { write(t, root, "mock/index.html", simplePage) }, true},
		{"a missing script appears", func() { write(t, root, "mock/later.js", "let a") }, true},
		{"a file that the page does not use changes", func() { write(t, root, "mock/unused.txt", "longer") }, false},
		{"a file outside the folder changes", func() { write(t, root, "beside.css", "longer") }, false},
	} {
		step.do()
		if got := b.hasToLoad(); got != step.want {
			t.Errorf("%s: load again = %v, want %v", step.name, got, step.want)
		}
		b.load()
		if b.hasToLoad() {
			t.Errorf("%s: the page never stops loading", step.name)
		}
	}
}

func TestAChangeIsNotLost(t *testing.T) {
	root, server := workspace(t, map[string]string{"index.html": simplePage, "style.css": "a{}"})
	address := open(t, server, ".")
	first := browse(t, address, "style.css")
	write(t, root, "style.css", "a{color:red}")
	second := browse(t, address, "style.css")
	if second.hasToLoad() {
		t.Error("a page that has the new file loads again")
	}
	if !first.hasToLoad() {
		t.Error("the page with the old file was not told, because another one has the new file already")
	}
	first.load()
	if first.hasToLoad() || second.hasToLoad() {
		t.Error("both pages are new, and one loads again")
	}
	write(t, root, "style.css", "a{color:green}")
	get(t, address+"files/style.css")
	if !first.hasToLoad() || !second.hasToLoad() {
		t.Error("a change that a request found first was not told")
	}
}

func TestTwoPagesChangeOnTheirOwn(t *testing.T) {
	root, server := workspace(t, map[string]string{
		"one/index.html": simplePage, "one/style.css": "a{}", "two/index.html": simplePage, "two/style.css": "a{}",
	})
	one := browse(t, open(t, server, "one"), "style.css")
	two := browse(t, open(t, server, "two"), "style.css")
	write(t, root, "two/style.css", "a{color:red}")
	if one.hasToLoad() {
		t.Error("the page that did not change loads again")
	}
	if !two.hasToLoad() {
		t.Error("the page that changed does not load again")
	}
}

func TestPageThatIsNotShownSaysWhy(t *testing.T) {
	root, server := workspace(t, map[string]string{"mock/index.html": simplePage, "mock/R&D.html": simplePage, "mock/credentials.html": simplePage})
	address := open(t, server, "mock/R&D.html") + "files/"
	if err := os.Remove(filepath.Join(root, "mock", "index.html")); err != nil {
		t.Fatal(err)
	}
	for path, want := range map[string]struct {
		status int
		text   string
	}{
		"":                 {http.StatusNotFound, "index.html is not there"},
		"%3Cscript%3E.htm": {http.StatusNotFound, "&lt;script&gt;.htm is not there"},
		"credentials.html": {http.StatusForbidden, security.DenyReadMessage},
		"R&D.html/x.html":  {0, "/page.js"},
	} {
		got := get(t, address+path)
		if strings.Contains(got.body, filepath.Base(root)) {
			t.Errorf("%q tells the page where the workspace is: %s", path, got.body)
		}
		if want.status == 0 {
			want.status = got.status
		}
		if got.status != want.status || !strings.Contains(got.body, want.text) || !strings.Contains(got.body, "/page.js") {
			t.Errorf("%q: %d %s, want %d and %q", path, got.status, got.body, want.status, want.text)
		}
	}
}

func TestTheNumberOfComparedFilesIsLimited(t *testing.T) {
	p := newPage("index.html", "http://127.0.0.1:1/x/")
	for i := range maxWatched + 1 {
		if p.full {
			t.Fatalf("full after %d files", i)
		}
		p.note(strings.Repeat("a", i+1), stamp{})
	}
	if now := p.check(func(string) stamp { return stamp{} }); !now.Full || now.Version != 1 || len(p.seen) != maxWatched {
		t.Errorf("after too many files: %+v and %d files", now, len(p.seen))
	}
}

func TestClose(t *testing.T) {
	root, server := workspace(t, map[string]string{"index.html": simplePage, "big.bin": strings.Repeat("x", 8<<20)})
	if err := New(root, nil).Close(); err != nil {
		t.Errorf("Close before a page: %v", err)
	}
	address := open(t, server, ".")
	client := &http.Client{Transport: &http.Transport{}}
	defer client.CloseIdleConnections()
	idle, err := client.Get(address)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(io.Discard, idle.Body); err != nil {
		t.Fatal(err)
	}
	idle.Body.Close()
	busy, err := client.Get(address + "files/big.bin")
	if err != nil {
		t.Fatal(err)
	}
	defer busy.Body.Close()

	for range 2 {
		if err := server.Close(); err != nil {
			t.Errorf("Close: %v", err)
		}
	}
	if response, err := client.Get(address); err == nil {
		response.Body.Close()
		t.Error("the address still answers")
	}
	if address, err := server.Open("."); err == nil {
		t.Errorf("Open after Close = %s", address)
	}
	left := ""
	for range 100 {
		stacks := make([]byte, 1<<20)
		left = string(stacks[:runtime.Stack(stacks, true)])
		if !strings.Contains(left, "preview.(*Server)") && !strings.Contains(left, "http.(*conn).serve") {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Errorf("goroutines are left behind:\n%s", left)
}

func TestManyBrowsersAtOnce(t *testing.T) {
	root, server := workspace(t, map[string]string{"one/index.html": simplePage, "two/index.html": simplePage})
	var all sync.WaitGroup
	for i := range 8 {
		name := []string{"one", "two"}[i%2]
		all.Go(func() {
			address, err := server.Open(name)
			if err != nil {
				t.Errorf("Open(%q): %v", name, err)
				return
			}
			for range 10 {
				for _, path := range []string{"", "files/index.html", "files/style.css", "changes"} {
					response, err := http.Get(address + path)
					if err != nil {
						t.Error(err)
						return
					}
					response.Body.Close()
				}
			}
		})
	}
	for range 10 {
		write(t, root, "one/style.css", time.Now().String())
	}
	all.Wait()
	http.DefaultClient.CloseIdleConnections()
	if len(server.pages) != 2 {
		t.Errorf("two pages have %d addresses", len(server.pages))
	}
}
