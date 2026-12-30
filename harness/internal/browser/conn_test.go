package browser

import (
	"context"
	"errors"
	"io"
	"testing"
	"testing/synctest"
	"time"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	jsonv2 "github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/target"
)

// wire is a connection whose other end is the test.
type wire struct {
	sent, received chan *cdproto.Message
	closed         chan struct{}
}

func newWire() *wire {
	return &wire{sent: make(chan *cdproto.Message), received: make(chan *cdproto.Message), closed: make(chan struct{})}
}

func (w *wire) Read(_ context.Context, into *cdproto.Message) error {
	select {
	case message := <-w.received:
		*into = *message
		return nil
	case <-w.closed:
		return io.EOF
	}
}

func (w *wire) Write(_ context.Context, message *cdproto.Message) error {
	select {
	case w.sent <- message:
		return nil
	case <-w.closed:
		return io.ErrClosedPipe
	}
}

func (w *wire) Close() error { close(w.closed); return nil }

func TestConn(t *testing.T) {
	synctest.Test(t, func(t *testing.T) {
		w := newWire()
		c := newConn(w)
		go c.write()
		go c.read(func(session target.SessionID, _ string, _ jsonv2.Value) {
			// An event may be answered with a command, however slow the browser reads.
			for range 100 {
				send(c, session, target.CloseTarget, target.CloseTargetParams{TargetID: "t"})
			}
		})
		first := send(c, "", browser.GetVersion, cdp.Empty{})
		w.received <- &cdproto.Message{Method: "Some.event", SessionID: "s"}
		message := <-w.sent
		w.received <- &cdproto.Message{ID: 999, Result: jsonv2.Value(`{}`)}
		w.received <- &cdproto.Message{ID: message.ID, Result: jsonv2.Value(`{"product":"X/1","new":[1]}`)}
		if got, err := first.wait(t.Context()); err != nil || got.Product != "X/1" {
			t.Errorf("got %+v, %v", got, err)
		}

		ctx, cancel := context.WithTimeout(t.Context(), time.Second)
		defer cancel()
		if _, err := call(ctx, c, "", browser.GetVersion, cdp.Empty{}); !errors.Is(err, context.DeadlineExceeded) {
			t.Errorf("a command without an answer: %v", err)
		}
		gone := send(c, "s", browser.GetVersion, cdp.Empty{})
		c.drop("s")
		if _, err := gone.wait(t.Context()); !errors.Is(err, errGone) {
			t.Errorf("a command to a session that ended: %v", err)
		}
		open := send(c, "", browser.GetVersion, cdp.Empty{})
		if err := w.Close(); err != nil {
			t.Fatal(err)
		}
		if _, err := open.wait(t.Context()); !errors.Is(err, errLost) {
			t.Errorf("a command when the connection ended: %v", err)
		}
		if _, err := call(t.Context(), c, "", browser.GetVersion, cdp.Empty{}); !errors.Is(err, errLost) {
			t.Errorf("a command after the connection ended: %v", err)
		}
	})
}
