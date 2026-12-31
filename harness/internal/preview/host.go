package preview

import (
	"errors"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"sync"
	"time"
)

// host is the one address on this computer at which the program serves the pages of all its
// servers. It listens only while there is a page.
type host struct {
	mu     sync.Mutex
	server *http.Server
	// stopped is closed when server no longer accepts connections.
	stopped chan struct{}
	// address is where server listens. A request has to name it.
	address string
	// pages are the opened files by the secret part of their address.
	pages map[string]*page
}

// shared serves the pages of the program.
var shared = &host{pages: map[string]*page{}}

// listen starts the server if it does not run yet. The caller holds h.mu.
func (h *host) listen() error {
	if h.server != nil {
		return nil
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	address := listener.Addr().String()
	server := &http.Server{
		Handler:           http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { h.serve(w, r, address) }),
		ReadHeaderTimeout: 10 * time.Second,
		IdleTimeout:       time.Minute,
		ErrorLog:          slog.NewLogLogger(slog.Default().Handler(), slog.LevelWarn),
	}
	stopped := make(chan struct{})
	h.server, h.stopped, h.address = server, stopped, address
	go func() {
		defer close(stopped)
		if err := server.Serve(listener); !errors.Is(err, http.ErrServerClosed) {
			slog.Error("the preview server stopped", "err", err)
		}
	}()
	return nil
}

// drop ends the pages of one server, and stops listening when none is left.
func (h *host) drop(of *Server) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	for token, p := range h.pages {
		if p.of == of {
			delete(h.pages, token)
		}
	}
	if len(h.pages) > 0 || h.server == nil {
		return nil
	}
	err := h.server.Close()
	<-h.stopped
	h.server = nil
	return err
}

func (h *host) page(token string) *page {
	h.mu.Lock()
	defer h.mu.Unlock()
	return h.pages[token]
}

// serve answers one request. Whoever does not know a whole address learns nothing. The
// check of the host stops a web page that lets its own name lead to this computer.
func (h *host) serve(w http.ResponseWriter, r *http.Request, address string) {
	if r.Host != address {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		w.Header().Set("Allow", "GET, HEAD")
		w.WriteHeader(http.StatusMethodNotAllowed)
		return
	}
	token, rest, _ := strings.Cut(strings.TrimPrefix(r.URL.Path, "/"), "/")
	p := h.page(token)
	if p == nil {
		w.WriteHeader(http.StatusNotFound)
		return
	}
	p.of.serve(w, r, p, rest)
}
