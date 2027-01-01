package provider

import (
	"context"
	"errors"
	"io"
	"net/http"
	"time"
)

// ErrIdle means that a server stopped sending in the middle of a reply.
var ErrIdle = errors.New("the server stopped sending in the middle of a reply")

// DoStream sends a request whose reply is streamed. The timeout of the client then
// limits the silence between two pieces, not the length of the whole reply. A reply that
// is too late fails with [ErrIdle].
func DoStream(c *http.Client, req *http.Request) (*http.Response, error) {
	client := *c
	client.Timeout = 0
	if c.Timeout <= 0 {
		return client.Do(req)
	}
	ctx, cancel := context.WithCancelCause(req.Context())
	body := &idleBody{ctx: ctx, cancel: cancel, limit: c.Timeout}
	body.timer = time.AfterFunc(body.limit, func() { cancel(ErrIdle) })
	resp, err := client.Do(req.WithContext(ctx))
	if err != nil {
		err = body.reason(err)
		body.stop()
		return resp, err
	}
	body.ReadCloser = resp.Body
	resp.Body = body
	return resp, nil
}

type idleBody struct {
	io.ReadCloser
	ctx    context.Context
	cancel context.CancelCauseFunc
	timer  *time.Timer
	limit  time.Duration
}

func (b *idleBody) Read(p []byte) (int, error) {
	n, err := b.ReadCloser.Read(p)
	if n > 0 {
		b.timer.Reset(b.limit)
	}
	if err != nil && err != io.EOF {
		err = b.reason(err)
	}
	return n, err
}

func (b *idleBody) Close() error {
	defer b.stop()
	return b.ReadCloser.Close()
}

func (b *idleBody) reason(err error) error {
	if errors.Is(context.Cause(b.ctx), ErrIdle) {
		return ErrIdle
	}
	return err
}

func (b *idleBody) stop() {
	b.timer.Stop()
	b.cancel(nil)
}

// LiveReply passes on the pieces of one attempt at a call. When the attempt fails, it takes
// back the pieces that were shown.
type LiveReply struct {
	// Show may be nil.
	Show  func(Delta)
	shown bool
}

// Delta passes on a piece.
func (l *LiveReply) Delta(d Delta) {
	if l.Show != nil && d != (Delta{}) {
		l.shown = true
		l.Show(d)
	}
}

// Fail takes back what was shown.
func (l *LiveReply) Fail() {
	if l.shown {
		l.Show(Delta{Reset: true})
	}
}
