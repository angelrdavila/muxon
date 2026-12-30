package browser

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
)

const (
	// callLimit bounds a call. Time in which the user is asked does not count.
	callLimit = 30 * time.Second
	// quietTime is how long nothing may happen before a page counts as quiet.
	quietTime = 500 * time.Millisecond
	// settleLimit bounds the wait for a quiet page, and restlessLimit the next waits for
	// a page that did not get quiet.
	settleLimit   = 10 * time.Second
	restlessLimit = 3 * time.Second
	// answerLimit is how long a page may take to answer a question that needs no time.
	answerLimit = 5 * time.Second
)

// busy is why a page that does not respond is not finished.
const busy = "it does not respond, because a script keeps it busy"

var (
	errLimit   = fmt.Errorf("the browser did not finish within %s", callLimit)
	errStuck   = errors.New("the page does not respond, because a script keeps it busy. Open goes on in a new tab")
	errCrashed = errors.New("the page crashed. Open goes on in a new tab")
	errComing  = errors.New("the site has not answered yet. Read the page again later, or open another one")
	errEnded   = errors.New("the browser has ended: it crashed, or its window was closed. Open starts a new one, without the sign-ins of the old one")
)

// limit ends a call that takes too long.
type limit struct {
	cancel context.CancelCauseFunc

	mu    sync.Mutex
	timer *time.Timer
	left  time.Duration
	since time.Time
	// asked is how long the call waited for the user.
	asked time.Duration
}

func newLimit(ctx context.Context) (context.Context, *limit) {
	ctx, cancel := context.WithCancelCause(ctx)
	l := &limit{cancel: cancel, left: callLimit}
	l.start()
	return ctx, l
}

func (l *limit) start() {
	l.since = time.Now()
	l.timer = time.AfterFunc(l.left, func() { l.cancel(errLimit) })
}

func (l *limit) pause() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.timer.Stop()
	l.left -= time.Since(l.since)
	l.since = time.Now()
}

func (l *limit) resume() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.asked += time.Since(l.since)
	l.start()
}

func (l *limit) end() {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.timer.Stop()
	l.cancel(nil)
}

// action is one call of the user of the package.
type action struct {
	ctx     context.Context
	e       *engine
	approve Approve
	limit   *limit
	// refused is what approve said about the last site that was not allowed.
	refused error
	// unfinished says why the page may still change.
	unfinished string
}

// calm is what page.js says about a document.
type calm struct {
	Since   float64 `json:"since"`
	Changes int     `json:"changes"`
}

// ready answers what the page wanted since the last call and returns the current tab.
func (a *action) ready() (sight, error) {
	for {
		t, open := a.e.current()
		switch {
		case !open || a.e.over():
			return t, errEnded
		case t.crashed:
			return t, errCrashed
		case len(t.held) == 0:
			return t, nil
		}
		if err := a.decide(t); err != nil {
			return t, err
		}
	}
}

// settle returns when the current page is quiet or when the limit is reached. It asks
// about each site that the page wants to go to. waiting says what else is not done yet,
// and may be nil.
func (a *action) settle(waiting func() string) error {
	start, asked := time.Now(), a.limit.asked
	a.unfinished = ""
	for {
		t, err := a.ready()
		if err != nil {
			return err
		}
		if t.stuck {
			return a.giveUp(t, busy)
		}
		reason := ""
		if waiting != nil {
			reason = waiting()
		}
		pause := settleLimit
		if reason == "" {
			if pause, reason, err = a.quiet(t, start); err != nil {
				return err
			}
		}
		if pause == 0 {
			return nil
		}
		left := settleLimit
		if t.restless != "" && t.restless == t.loader {
			left = restlessLimit
		}
		left -= time.Since(start) - (a.limit.asked - asked)
		if left <= 0 {
			return a.giveUp(t, reason)
		}
		if err := a.pause(min(pause, left)); err != nil {
			return err
		}
	}
}

// pause waits for news, but not longer than limit.
func (a *action) pause(limit time.Duration) error {
	timer := time.NewTimer(limit)
	defer timer.Stop()
	select {
	case <-a.e.news:
	case <-timer.C:
	case <-a.e.lost:
		return errEnded
	case <-a.ctx.Done():
		return context.Cause(a.ctx)
	}
	return nil
}

// quiet returns zero when the page is quiet, or how long to wait before the next look
// and what the page is still doing.
func (a *action) quiet(t sight, start time.Time) (time.Duration, string, error) {
	switch {
	case !t.ready:
		return settleLimit, "the new tab is not ready", nil
	case t.running > 0:
		reason := plainWord(t.sample.method) + " " + quoteURL(t.sample.url) + " is running"
		if t.running > 1 {
			reason += fmt.Sprintf(", and %d more requests", t.running-1)
		}
		return settleLimit, reason, nil
	case t.loading:
		return settleLimit, "the browser is still loading it", nil
	}
	last := start
	if t.active.After(last) {
		last = t.active
	}
	if wait := quietTime - time.Since(last); wait > 0 {
		return wait, "it is still loading", nil
	}
	changed, err := a.changed(t)
	if errors.Is(err, errStuck) {
		return settleLimit, busy, nil
	}
	return max(0, quietTime-changed), "its content keeps changing", err
}

// changed returns how long ago the document of a tab or of one of its frames changed.
func (a *action) changed(t sight) (time.Duration, error) {
	var asked []pending[runtime.EvaluateResult]
	for _, p := range a.e.places(t.id) {
		asked = append(asked, send(a.e.conn, p.session, runtime.Evaluate, runtime.EvaluateParams{
			Expression: "muxon.calm()", ContextID: p.id, ReturnByValue: yes(),
		}))
	}
	ctx, cancel := context.WithTimeoutCause(a.ctx, answerLimit, errStuck)
	defer cancel()
	last := quietTime
	for _, p := range asked {
		answer, err := p.wait(ctx)
		switch {
		case a.ctx.Err() != nil:
			return 0, context.Cause(a.ctx)
		case errors.Is(err, errStuck):
			a.e.change(t.id, func(t *tab) { t.stuck = true })
			a.e.tell()
			return 0, errStuck
		case errors.Is(err, errLost):
			return 0, errEnded
		}
		var c calm
		// A document that went away in the meantime has nothing to say.
		if err == nil && answer.Result != nil && unmarshal(answer.Result.Value, &c) == nil {
			last = min(last, time.Duration(c.Since*float64(time.Millisecond)))
		}
	}
	return last, nil
}

// spot is a world of page.js with its session.
type spot struct {
	session target.SessionID
	frame   cdp.FrameID
	id      runtime.ExecutionContextID
}

func (e *engine) places(id target.ID) []spot {
	e.mu.Lock()
	defer e.mu.Unlock()
	var places []spot
	for _, s := range e.sessions {
		if s.tab == nil || s.tab.id != id {
			continue
		}
		for frame, p := range s.worlds {
			places = append(places, spot{session: s.id, frame: frame, id: p.id})
		}
	}
	return places
}

// giveUp stops waiting for a page. What keeps it busy now does not count any more.
func (a *action) giveUp(t sight, reason string) error {
	a.unfinished = "The page is still loading: " + reason + "."
	a.e.change(t.id, func(t *tab) {
		t.restless = t.loader
		for _, s := range a.e.sessions {
			if s.tab == nil || s.tab.id != t.id {
				continue
			}
			for id, r := range s.requests {
				r.ignored = true
				s.requests[id] = r
			}
		}
	})
	if t.coming != "" || t.stuck || !t.ready {
		return nil
	}
	// The rest of the call must not wait for a page that does not respond.
	if _, err := a.changed(t); !errors.Is(err, errStuck) {
		return err
	}
	return nil
}
