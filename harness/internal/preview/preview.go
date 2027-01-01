// Package preview shows files of a folder, such as a workspace, to a browser on this
// computer. HTML is shown as it is. Every other file gets a page that shows what is in it, or
// what it is, and that page follows the same rules.
//
// The page is untrusted: a model wrote it, and it may hold text from anywhere. The
// address therefore leads to a frame page of muxon's own, and the file is shown in a
// sandboxed iframe inside it. The sandbox gives the file an origin of its own, without
// cookies or storage, and the policy of the frame page keeps the iframe from going to
// another site, which a page at the top could always do. Browsers have no policy against
// WebRTC, against rel=prerender in Chromium, or against looking up the name of a site. A
// page that sets out to use them can still tell another site what its own folder holds.
//
// The frame page asks the server twice a second whether a file changed, and the server
// compares files only then. So nothing is watched while no page is open.
package preview

import (
	"crypto/rand"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

const indexFile = "index.html"

var errClosed = errors.New("the preview server is closed")

// Server shows files of one folder, such as a workspace. The servers of a program share one
// address on this computer. A Server is safe for concurrent use.
type Server struct {
	root   string
	policy *security.Policy

	mu     sync.Mutex
	closed bool
}

// New returns a server for the files of a folder. It does not listen yet.
func New(root string, policy *security.Policy) *Server {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if policy == nil {
		policy = security.NewPolicy()
	}
	return &Server{root: root, policy: policy}
}

// Root is the folder whose files the server shows.
func (s *Server) Root() string { return s.root }

// Open returns the address that shows a file, or the index.html of a folder. path is relative
// to the folder of the server. The same path keeps its address until Close, after which Open
// fails.
func (s *Server) Open(path string) (string, error) {
	found, err := s.File(path)
	if err != nil {
		return "", err
	}
	file := found.Name
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errClosed
	}
	shared.mu.Lock()
	defer shared.mu.Unlock()
	for _, p := range shared.pages {
		if p.of == s && p.file == file {
			return p.url, nil
		}
	}
	if err := shared.listen(); err != nil {
		return "", fmt.Errorf("start the preview server: %w", err)
	}
	token := rand.Text()
	p := newPage(s, file, "http://"+shared.address+"/"+token+"/")
	shared.pages[token] = p
	return p.url, nil
}

// Used returns the files that browsers asked for to show a file that Open returned an address
// for, relative to the folder of the server and sorted. A file that is missing is among them.
func (s *Server) Used(path string) []string {
	name, err := s.startName(path)
	if err != nil {
		return nil
	}
	shared.mu.Lock()
	defer shared.mu.Unlock()
	for _, p := range shared.pages {
		if p.of == s && p.file == name {
			return p.used()
		}
	}
	return nil
}

// Close ends every address of the server. A page that is still open stays as it is and says
// that it no longer changes.
func (s *Server) Close() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.closed = true
	return shared.drop(s)
}

// startName returns the name of the file that a page of path starts with, relative to the
// folder of the server and with slashes. The file may be missing.
func (s *Server) startName(name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", errors.New("the path has to be relative to the workspace, and inside it")
	}
	file := path.Clean(filepath.ToSlash(name))
	if info, err := os.Stat(s.abs(file)); err == nil && info.IsDir() {
		file = path.Join(file, indexFile)
	}
	return file, nil
}

// abs returns the absolute path of a file of the folder.
func (s *Server) abs(name string) string {
	return filepath.Join(s.root, filepath.FromSlash(name))
}

// serve answers a request for something of p. rest is what follows the secret part of its
// address.
func (s *Server) serve(w http.ResponseWriter, r *http.Request, p *page, rest string) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Referrer-Policy", "no-referrer")
	name, isFile := strings.CutPrefix(rest, "files/")
	switch {
	case isFile:
		s.serveFile(w, r, p, name)
	case rest == "":
		s.serveFrame(w, p)
	case rest == "page.js":
		serveBytes(w, r, "text/javascript; charset=utf-8", pageScript)
	case rest == "changes":
		s.serveChanges(w, p)
	default:
		w.WriteHeader(http.StatusNotFound)
	}
}

// escaped returns a path for use in an address.
func escaped(name string) string {
	return (&url.URL{Path: name}).EscapedPath()
}
