// Package preview shows an HTML or Markdown file of a workspace to a browser on this
// computer. Markdown becomes a page like any other, and follows the same rules.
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
	"log/slog"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

const indexFile = "index.html"

var errClosed = errors.New("the preview server is closed")

// Server shows files of one workspace. It is safe for concurrent use.
type Server struct {
	root   string
	policy *security.Policy

	mu     sync.Mutex
	closed bool
	server *http.Server
	// stopped is closed when server no longer accepts connections.
	stopped chan struct{}
	// host is the address that server listens on. A request has to name it.
	host string
	// pages are the opened files by the secret part of their address.
	pages map[string]*page
}

// New returns a server for the files of a workspace. It does not listen yet.
func New(root string, policy *security.Policy) *Server {
	if abs, err := filepath.Abs(root); err == nil {
		root = abs
	}
	if policy == nil {
		policy = security.NewPolicy()
	}
	return &Server{root: root, policy: policy, pages: map[string]*page{}}
}

// Open returns the address that shows an HTML or Markdown file, or the index.html of a
// folder. path is relative to the workspace. The same path keeps its address until Close,
// after which Open fails.
func (s *Server) Open(path string) (string, error) {
	file, err := s.Find(path)
	if err != nil {
		return "", err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return "", errClosed
	}
	for _, p := range s.pages {
		if p.file == file {
			return p.url, nil
		}
	}
	if err := s.listen(); err != nil {
		return "", fmt.Errorf("start the preview server: %w", err)
	}
	token := rand.Text()
	p := newPage(file, "http://"+s.host+"/"+token+"/")
	s.pages[token] = p
	return p.url, nil
}

// Close stops the server and ends every address. A page that is still open stays as it is
// and says that it no longer changes.
func (s *Server) Close() error {
	s.mu.Lock()
	server := s.server
	s.closed, s.server, s.pages = true, nil, nil
	s.mu.Unlock()
	if server == nil {
		return nil
	}
	err := server.Close()
	<-s.stopped
	return err
}

// listen starts the server if it does not run yet. The caller holds s.mu.
func (s *Server) listen() error {
	if s.server != nil {
		return nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	server := &http.Server{
		Handler:           http.HandlerFunc(s.serve),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	stopped := make(chan struct{})
	s.server, s.stopped, s.host = server, stopped, listener.Addr().String()
	go func() {
		defer close(stopped)
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("the preview server stopped", "err", err)
		}
	}()
	return nil
}

// Find returns the name of the file that Open shows for path, relative to the workspace
// and with slashes. It fails if Open would refuse the file, and it does not listen.
func (s *Server) Find(path string) (string, error) {
	file, err := s.pageFile(path)
	if err != nil {
		return "", fmt.Errorf("preview %q: %w", path, err)
	}
	return file, nil
}

func (s *Server) pageFile(name string) (string, error) {
	if !filepath.IsLocal(name) {
		return "", errors.New("the path has to be relative to the workspace, and inside it")
	}
	file := path.Clean(filepath.ToSlash(name))
	if info, err := os.Stat(s.abs(file)); err == nil && info.IsDir() {
		file = path.Join(file, indexFile)
	}
	opened, err := s.open(path.Dir(file), file)
	if err != nil {
		return "", err
	}
	defer opened.Close()
	kind, err := contentType(file, opened)
	if err != nil {
		return "", err
	}
	if !isHTML(kind) && !isMarkdown(kind) {
		return "", fmt.Errorf("this is not an HTML or Markdown file, but %s", kind)
	}
	return file, nil
}

// abs returns the absolute path of a file of the workspace.
func (s *Server) abs(name string) string {
	return filepath.Join(s.root, filepath.FromSlash(name))
}

func (s *Server) page(token string) *page {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.pages[token]
}

// serve answers one request. Whoever does not know a whole address learns nothing. The
// check of the host stops a web page that lets its own name lead to this computer.
func (s *Server) serve(w http.ResponseWriter, r *http.Request) {
	if r.Host != s.host {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	p := s.page(token)
	if p == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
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
