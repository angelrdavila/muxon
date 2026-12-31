package preview

import (
	"bytes"
	"crypto/rand"
	_ "embed"
	"encoding/json"
	"errors"
	"html/template"
	"io/fs"
	"log/slog"
	"maps"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// maxWatched limits how many files of a page are compared, because a page can ask for any
// number of names. The page says so when it is reached.
const maxWatched = 4096

var (
	//go:embed frame.html
	frameSource string
	//go:embed missing.html
	missingSource string
	//go:embed page.js
	pageScript []byte

	frameTemplate   = template.Must(template.New("frame").Parse(frameSource))
	missingTemplate = template.Must(template.New("missing").Parse(missingSource))
)

// page is one opened file and what browsers got for it.
type page struct {
	// of is the server that opened the page.
	of *Server
	// file is the opened file, relative to the folder of the server. Only its own folder is
	// served.
	file string
	url  string

	mu sync.Mutex
	// version counts the changes of the files that browsers asked for. A browser that
	// loaded an older version has to load the page again.
	version int
	// seen is how each of these files was when a browser asked for it. A file that is
	// missing is in it as well, because it may appear.
	seen map[string]stamp
	full bool
}

// stamp tells two states of a file apart. The zero value is a file that is not there.
type stamp struct{ size, modified int64 }

func newPage(of *Server, file, url string) *page {
	return &page{of: of, file: file, url: url, version: 1, seen: map[string]stamp{}}
}

// filesURL is the address of the folder that the page may use.
func (p *page) filesURL() string { return p.url + "files/" }

// policy is the Content Security Policy of everything in the folder. The sandbox makes the
// file a page without an origin, also when its own address is opened without the frame.
func (p *page) policy() string {
	return strings.Join([]string{
		"sandbox " + sandbox,
		"default-src " + p.filesURL() + " data: blob: 'unsafe-inline' 'unsafe-eval'",
		"script-src " + p.filesURL() + " " + p.url + "page.js data: blob: 'unsafe-inline' 'unsafe-eval'",
		"frame-src " + p.filesURL(),
		"base-uri " + p.filesURL(),
		"form-action " + p.filesURL(),
	}, "; ")
}

// sandbox is what a page may do: run scripts, use its own forms, and ask with a dialog.
const sandbox = "allow-scripts allow-forms allow-modals"

// note remembers how a file was right before a browser got it.
func (p *page) note(name string, now stamp) {
	p.mu.Lock()
	defer p.mu.Unlock()
	before, known := p.seen[name]
	if !known && len(p.seen) >= maxWatched {
		p.full = true
		return
	}
	if known && before != now {
		p.version++
	}
	p.seen[name] = now
}

func (p *page) used() []string {
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Sorted(maps.Keys(p.seen))
}

// changes is what the frame page learns about the files of its page.
type changes struct {
	Version int `json:"version"`
	// Full is set when the page asked for more files than are compared.
	Full bool `json:"full"`
}

// check compares every file that a browser asked for with how it was then.
func (p *page) check(stat func(name string) stamp) changes {
	p.mu.Lock()
	defer p.mu.Unlock()
	changed := false
	for name, before := range p.seen {
		if now := stat(name); now != before {
			p.seen[name] = now
			changed = true
		}
	}
	if changed {
		p.version++
	}
	return changes{Version: p.version, Full: p.full}
}

func (s *Server) stat(name string) stamp {
	info, err := os.Stat(s.abs(name))
	if err != nil {
		return stamp{}
	}
	return stamp{size: info.Size(), modified: info.ModTime().UnixNano()}
}

func (s *Server) serveChanges(w http.ResponseWriter, p *page) {
	w.Header().Set("Content-Type", "application/json")
	if err := json.NewEncoder(w).Encode(p.check(s.stat)); err != nil {
		slog.Debug("answer a preview", "err", err)
	}
}

// serveFrame answers with the page of muxon's own that holds the opened file.
func (s *Server) serveFrame(w http.ResponseWriter, p *page) {
	nonce := rand.Text()
	w.Header().Set("Content-Security-Policy", strings.Join([]string{
		"default-src 'none'",
		"script-src 'nonce-" + nonce + "'",
		"style-src 'nonce-" + nonce + "'",
		"img-src data:",
		"connect-src " + p.url + "changes",
		"frame-src " + p.filesURL(),
		"base-uri 'none'",
		"form-action 'none'",
		"frame-ancestors 'none'",
	}, "; "))
	render(w, http.StatusOK, frameTemplate, map[string]any{
		"Nonce": nonce, "Sandbox": sandbox, "File": p.file, "Files": p.filesURL(),
		"Start":   p.filesURL() + escaped(path.Base(p.file)),
		"Changes": p.url + "changes", "Version": p.check(s.stat).Version,
	})
}

// serveFile answers with a file of the folder of p. The origin that the sandbox gives the
// page is "null", and fonts, modules and requests of scripts need a permission for it. A
// browser that wants to show the file without the frame page is sent to that instead. A file
// that is not HTML is drawn when it is the page, and text documents also when a link leads
// there. A script gets the file itself, and so does a page that asks with [rawQuery].
func (s *Server) serveFile(w http.ResponseWriter, r *http.Request, p *page, name string) {
	if r.Header.Get("Sec-Fetch-Dest") == "document" && !r.URL.Query().Has(printQuery) {
		redirect(w, p.url)
		return
	}
	w.Header().Set("Content-Security-Policy", p.policy())
	w.Header().Set("Access-Control-Allow-Origin", "null")
	if name == "" || strings.HasSuffix(name, "/") {
		name += indexFile
	}
	if _, err := filepath.Localize(name); err != nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	dir := path.Dir(p.file)
	file := path.Join(dir, name)
	if info, err := os.Stat(s.abs(file)); err == nil && info.IsDir() {
		redirect(w, escaped(r.URL.Path+"/"))
		return
	}
	p.note(file, s.stat(file))
	opened, err := s.open(dir, file)
	if err != nil {
		refuse(w, p, name, err)
		return
	}
	defer opened.Close()
	kind, media, err := kindOf(file, opened)
	if err != nil {
		refuse(w, p, name, plain(err))
		return
	}
	isPage := file == p.file && !r.URL.Query().Has(rawQuery)
	if (kind == Markdown || kind == Word) && r.Header.Get("Sec-Fetch-Dest") == "iframe" {
		isPage = true
	}
	if kind != HTML && !isPage {
		w.Header().Set("Content-Type", media)
		http.ServeContent(w, r, "", time.Time{}, opened)
		return
	}
	text, charset, err := draw(name, kind, opened)
	if err != nil {
		refuse(w, p, name, err)
		return
	}
	serveBytes(w, r, "text/html"+charset, withScript(text, p.url+"page.js"))
}

// refuse says why a file is not shown. The text is only seen when the file was to be the
// page itself. That page loads again when the file changes or appears.
func refuse(w http.ResponseWriter, p *page, name string, err error) {
	status := http.StatusForbidden
	if errors.Is(err, fs.ErrNotExist) {
		status = http.StatusNotFound
	}
	render(w, status, missingTemplate, map[string]any{
		"File": name, "Script": p.url + "page.js", "Missing": status == http.StatusNotFound, "Reason": err.Error(),
	})
}

func redirect(w http.ResponseWriter, address string) {
	w.Header().Set("Location", address)
	w.WriteHeader(http.StatusFound)
}

func render(w http.ResponseWriter, status int, page *template.Template, data any) {
	var out bytes.Buffer
	if err := page.Execute(&out, data); err != nil {
		slog.Error("draw a preview", "err", err)
		w.WriteHeader(http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	if _, err := out.WriteTo(w); err != nil {
		slog.Debug("answer a preview", "err", err)
	}
}

func serveBytes(w http.ResponseWriter, r *http.Request, kind string, content []byte) {
	w.Header().Set("Content-Type", kind)
	http.ServeContent(w, r, "", time.Time{}, bytes.NewReader(content))
}
