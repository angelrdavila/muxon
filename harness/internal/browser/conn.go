package browser

import (
	"context"
	"errors"
	"fmt"
	"sync"

	"github.com/chromedp/cdproto"
	"github.com/chromedp/cdproto/cdp"
	jsonv2 "github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/target"
	"github.com/chromedp/chromedp"
)

var (
	errLost = errors.New("the connection to the browser is lost")
	errGone = errors.New("this part of the browser is closed")
)

// conn sends commands to a browser and hands its events on, in the order in which the
// browser sent them.
type conn struct {
	transport chromedp.Transport
	// lost is closed when the connection has ended.
	lost chan struct{}
	// queued has a value when something is in queue.
	queued chan struct{}

	mu      sync.Mutex
	next    int64
	queue   []*cdproto.Message
	waiting map[int64]waiter
}

type waiter struct {
	session target.SessionID
	reply   chan reply
}

type reply struct {
	result jsonv2.Value
	err    error
}

func newConn(transport chromedp.Transport) *conn {
	return &conn{
		transport: transport, lost: make(chan struct{}), queued: make(chan struct{}, 1), waiting: map[int64]waiter{},
	}
}

// write sends what is queued until the connection ends. The browser may stop reading, so
// nobody else waits for a write.
func (c *conn) write() {
	for {
		select {
		case <-c.lost:
			return
		case <-c.queued:
		}
		c.mu.Lock()
		queue := c.queue
		c.queue = nil
		c.mu.Unlock()
		for _, message := range queue {
			if err := c.transport.Write(context.Background(), message); err != nil {
				c.answer(message.ID, reply{err: fmt.Errorf("%w: %w", errLost, err)})
			}
		}
	}
}

// handler gets an event of a session. It must not wait for a reply, because replies
// arrive on the same goroutine.
type handler func(session target.SessionID, method string, params jsonv2.Value)

// read calls handle for each event until the connection ends.
func (c *conn) read(handle handler) {
	defer close(c.lost)
	for {
		var message cdproto.Message
		if err := c.transport.Read(context.Background(), &message); err != nil {
			return
		}
		if message.Method != "" {
			handle(message.SessionID, string(message.Method), message.Params)
			continue
		}
		answer := reply{result: message.Result}
		if message.Error != nil {
			answer.err = message.Error
		}
		c.answer(message.ID, answer)
	}
}

func (c *conn) answer(id int64, answer reply) {
	c.mu.Lock()
	w, ok := c.waiting[id]
	delete(c.waiting, id)
	c.mu.Unlock()
	if ok {
		w.reply <- answer
	}
}

// drop ends the calls to a session that is closed. The browser does not answer them.
func (c *conn) drop(session target.SessionID) {
	c.mu.Lock()
	defer c.mu.Unlock()
	for id, w := range c.waiting {
		if w.session == session {
			delete(c.waiting, id)
			w.reply <- reply{err: errGone}
		}
	}
}

// pending is a command that was sent.
type pending[R any] struct {
	conn  *conn
	id    int64
	name  string
	reply chan reply
}

// send queues a command. It never waits, so that events can be answered with commands.
// Commands arrive in the order in which they were sent. An empty session means the
// browser itself.
func send[P, R any](c *conn, session target.SessionID, command cdp.Command[P, R], params P) pending[R] {
	p := pending[R]{conn: c, name: command.Method, reply: make(chan reply, 1)}
	raw, err := jsonv2.Marshal(params, chromedp.DefaultMarshalOptions)
	if err != nil {
		p.reply <- reply{err: err}
		return p
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.next++
	p.id = c.next
	c.waiting[p.id] = waiter{session: session, reply: p.reply}
	c.queue = append(c.queue, &cdproto.Message{ID: p.id, SessionID: session, Method: cdproto.MethodType(command.Method), Params: raw})
	select {
	case c.queued <- struct{}{}:
	default:
	}
	return p
}

// wait returns the reply.
func (p pending[R]) wait(ctx context.Context) (R, error) {
	var result R
	var answer reply
	select {
	case answer = <-p.reply:
	case <-ctx.Done():
		p.forget()
		return result, context.Cause(ctx)
	case <-p.conn.lost:
		p.forget()
		select {
		case answer = <-p.reply:
		default:
			return result, errLost
		}
	}
	if answer.err != nil {
		return result, fmt.Errorf("%s: %w", p.name, answer.err)
	}
	if err := jsonv2.Unmarshal(answer.result, &result, chromedp.DefaultUnmarshalOptions); err != nil {
		return result, fmt.Errorf("%s: read the reply: %w", p.name, err)
	}
	return result, nil
}

func (p pending[R]) forget() {
	p.conn.mu.Lock()
	defer p.conn.mu.Unlock()
	delete(p.conn.waiting, p.id)
}

// call sends a command and waits for the reply.
func call[P, R any](ctx context.Context, c *conn, session target.SessionID, command cdp.Command[P, R], params P) (R, error) {
	return send(c, session, command, params).wait(ctx)
}

// decode returns the payload of an event, or false when this version of the protocol
// does not fit.
func decode[E any](_ cdp.Event[E], raw jsonv2.Value) (E, bool) {
	var event E
	err := jsonv2.Unmarshal(raw, &event, chromedp.DefaultUnmarshalOptions)
	return event, err == nil
}
