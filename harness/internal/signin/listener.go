package signin

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"html"
	"net"
	"net/http"
	"net/url"
	"time"
)

const (
	defaultRedirect = "http://127.0.0.1/callback"
	closeWait       = 2 * time.Second
	readWait        = 10 * time.Second
)

// listener waits on this computer for the browser to come back.
type listener struct{ server *http.Server }

// listen waits on the address redirect and gives take the parameters of each visit. It
// returns the address with the port that it uses.
func listen(redirect string, take func(url.Values) error) (*listener, string, error) {
	address, err := url.Parse(cmp.Or(redirect, defaultRedirect))
	if err != nil || address.Scheme != "http" || !loopback(address.Hostname()) {
		return nil, "", errors.New("the redirect of a sign-in must be an http address on 127.0.0.1 or localhost")
	}
	sockets, port, err := sockets(address.Hostname(), cmp.Or(address.Port(), "0"))
	if err != nil {
		return nil, "", err
	}
	address.Host = net.JoinHostPort(address.Hostname(), port)
	path := cmp.Or(address.Path, "/")
	mux := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != path {
			http.NotFound(w, r)
			return
		}
		if err := take(r.URL.Query()); err != nil {
			answerPage(w, http.StatusBadRequest, "This did not work: "+err.Error()+".")
			return
		}
		answerPage(w, http.StatusOK, "muxon has the answer. You can close this page and go back to muxon.")
	})
	l := &listener{server: &http.Server{Handler: mux, ReadHeaderTimeout: readWait}}
	for _, socket := range sockets {
		go func() { _ = l.server.Serve(socket) }() // It ends when close is called.
	}
	return l, address.String(), nil
}

func loopback(host string) bool {
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

// sockets listens on host. A browser may take localhost for either kind of address, so
// that name listens on both if the computer has them. A port that is taken is replaced by
// a free one, which servers have to accept for an app (RFC 8252).
func sockets(host, port string) ([]net.Listener, string, error) {
	first := host
	if host == "localhost" {
		first = "127.0.0.1"
	}
	socket, err := net.Listen("tcp", net.JoinHostPort(first, port))
	if err != nil && port != "0" {
		socket, err = net.Listen("tcp", net.JoinHostPort(first, "0"))
	}
	if err != nil {
		return nil, "", err
	}
	_, port, err = net.SplitHostPort(socket.Addr().String())
	if err != nil {
		return nil, "", errors.Join(err, socket.Close())
	}
	all := []net.Listener{socket}
	if host == "localhost" {
		if second, err := net.Listen("tcp", net.JoinHostPort("::1", port)); err == nil {
			all = append(all, second)
		}
	}
	return all, port, nil
}

func answerPage(w http.ResponseWriter, status int, text string) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Cache-Control", "no-store")
	header.Set("Referrer-Policy", "no-referrer")
	header.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'")
	w.WriteHeader(status)
	fmt.Fprintf(w, `<!doctype html><html lang="en"><meta charset="utf-8"><meta name="color-scheme" content="light dark"><title>muxon</title>
<body style="font:16px/1.5 system-ui,sans-serif;max-width:32rem;margin:20vh auto;padding:0 1rem"><h1 style="font-size:1.25rem">muxon</h1><p>%s</p></body></html>`, html.EscapeString(text))
}

// close lets the last page reach the browser first.
func (l *listener) close() {
	ctx, cancel := context.WithTimeout(context.Background(), closeWait)
	defer cancel()
	if l.server.Shutdown(ctx) != nil {
		_ = l.server.Close()
	}
}
