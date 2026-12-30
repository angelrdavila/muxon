package browser

import (
	"cmp"
	"context"
	_ "embed"
	"errors"
	"slices"
	"sync"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	"github.com/chromedp/cdproto/emulation"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
)

// world is the name of the place beside the scripts of a page where page.js runs.
const world = "muxon"

//go:embed page.js
var helpers string

var errNoTab = errors.New("the browser did not open a tab")

// engine is a running browser and what is known about its pages. The goroutine that reads
// events changes it, and the one that makes a call looks at it.
type engine struct {
	*program
	// news has a value when something changed.
	news chan struct{}

	mu       sync.Mutex
	sessions map[target.SessionID]*session
	// tabs are the open ones. The last one is the current one.
	tabs []*tab
	// strange are the new tabs that no page opened, while muxon is making one of them.
	strange map[target.ID]*tab
	// foreign are the tabs that the user opened in the window. They are left alone.
	foreign  map[target.ID]bool
	visible  bool
	making   bool
	notices  journal
	problems journal
	outside  outside
}

// session is a connection to a tab, to a frame with a process of its own, or to a worker.
type session struct {
	id   target.SessionID
	kind string
	// parent is the session of the page or frame around this one.
	parent target.SessionID
	// tab is nil for a worker that serves more than one.
	tab *tab
	// worlds are where page.js runs, by frame.
	worlds map[cdp.FrameID]place
	// requests are the ones that run.
	requests map[network.RequestID]request
}

type place struct {
	id     runtime.ExecutionContextID
	unique string
}

// request is one that runs.
type request struct {
	method, url string
	loader      cdp.LoaderID
	// ignored is set when a page can be quiet while it runs.
	ignored bool
	// own is set when the browser made it, and not the page.
	own bool
}

// tab is a page in the browser.
type tab struct {
	id      target.ID
	session target.SessionID
	// ready is set when the tab is watched. It loads nothing before.
	ready bool
	url   string
	site  string
	// lost is the address that could not be loaded, when the browser shows an error of its
	// own instead of the page.
	lost string
	// loader names the document. It changes with each one.
	loader  cdp.LoaderID
	loading bool
	// coming is the request for the next document while its site did not answer yet. The
	// browser does not let anybody look at the page in that time.
	coming  network.RequestID
	crashed bool
	// stuck is set when a script does not let the page answer.
	stuck bool
	// closing is set when muxon closes the tab.
	closing bool
	// active is when something was last loaded.
	active time.Time
	// restless is the document that did not get quiet within the limit.
	restless cdp.LoaderID
	held     []held
	// granted are the sites that the page may go to until the next document is there.
	granted map[string]bool
}

// frame returns the main frame, which has the name of the tab.
func (t *tab) frame() cdp.FrameID { return cdp.FrameID(t.id) }

func yes() *bool { value := true; return &value }

// start starts a browser and watches it.
func start(ctx context.Context, opt Options) (*engine, error) {
	e := &engine{
		news: make(chan struct{}, 1), sessions: map[target.SessionID]*session{"": {kind: "browser"}},
		strange: map[target.ID]*tab{}, foreign: map[target.ID]bool{}, visible: opt.Visible,
	}
	p, err := launch(ctx, opt, func(p *program) handler {
		e.program = p
		return e.handle
	})
	if err != nil {
		return nil, err
	}
	attach := send(p.conn, "", target.SetAutoAttach, target.SetAutoAttachParams{
		AutoAttach: true, WaitForDebuggerOnStart: true, Flatten: yes(),
		Filter: target.Filter{{Type: "page"}, {Type: "service_worker"}, {Type: "shared_worker"}, {Exclude: true}},
	})
	downloads := send(p.conn, "", browser.SetDownloadBehavior, browser.SetDownloadBehaviorParams{
		Behavior: browser.SetDownloadBehaviorBehaviorDeny, EventsEnabled: yes(),
	})
	_, err = attach.wait(ctx)
	if err == nil {
		_, err = downloads.wait(ctx)
	}
	if err != nil {
		return nil, errors.Join(err, p.stop())
	}
	return e, nil
}

// tell wakes the call that waits for news.
func (e *engine) tell() {
	select {
	case e.news <- struct{}{}:
	default:
	}
}

// sight is what a call sees of the current tab.
type sight struct {
	tab
	// running are the requests that count, and one of them.
	running int
	sample  request
}

// address is where the page is, or would be if it could be loaded.
func (t *tab) address() string { return cmp.Or(t.lost, t.url) }

// current returns the tab that calls act on, or false when none is open.
func (e *engine) current() (sight, bool) {
	e.mu.Lock()
	defer e.mu.Unlock()
	if len(e.tabs) == 0 {
		return sight{}, false
	}
	now := sight{tab: *e.tabs[len(e.tabs)-1]}
	now.held, now.granted = slices.Clone(now.held), nil
	for _, s := range e.sessions {
		if s.tab == nil || s.tab.id != now.id {
			continue
		}
		for _, r := range s.requests {
			if !r.ignored {
				now.running++
				now.sample = r
			}
		}
	}
	return now, true
}

// change changes a tab that is still open.
func (e *engine) change(id target.ID, change func(*tab)) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, t := range e.tabs {
		if t.id == id {
			change(t)
		}
	}
}

// over reports whether the browser has ended.
func (e *engine) over() bool {
	select {
	case <-e.process.Done():
		return true
	case <-e.lost:
		return true
	default:
		return false
	}
}

// add opens an empty tab and makes it the current one.
func (e *engine) add(ctx context.Context) error {
	e.mu.Lock()
	e.making = true
	e.mu.Unlock()
	made, err := call(ctx, e.conn, "", target.CreateTarget, target.CreateTargetParams{URL: "about:blank"})
	for err == nil {
		e.mu.Lock()
		t := e.strange[made.TargetID]
		if t != nil {
			delete(e.strange, t.id)
			e.tabs = append(e.tabs, t)
		}
		e.mu.Unlock()
		if t != nil {
			err = e.watch(ctx, t.id, t.session)
			break
		}
		select {
		case <-e.news:
		case <-e.lost:
			err = errLost
		case <-ctx.Done():
			err = errNoTab
		}
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.making = false
	for id, t := range e.strange {
		delete(e.strange, id)
		e.ignore(id, t.session)
	}
	return err
}

// ignore lets a tab of the user go.
func (e *engine) ignore(id target.ID, session target.SessionID) {
	e.foreign[id] = true
	delete(e.sessions, session)
	e.release(session)
}

func (e *engine) release(session target.SessionID) {
	send(e.conn, session, runtime.RunIfWaitingForDebugger, cdp.Empty{})
}

// watch prepares a new tab, which loads nothing until this is done.
func (e *engine) watch(ctx context.Context, id target.ID, session target.SessionID) error {
	// A tab that a page opened answers the other commands only when it runs.
	if _, err := call(ctx, e.conn, session, fetch.Enable, fetch.EnableParams{
		Patterns: []*fetch.RequestPattern{{ResourceType: network.ResourceTypeDocument}},
	}); err != nil {
		return err
	}
	send(e.conn, session, emulation.SetFocusEmulationEnabled, emulation.SetFocusEmulationEnabledParams{Enabled: true})
	_, err := e.listen(session).wait(ctx)
	e.change(id, func(t *tab) { t.ready, t.active = true, time.Now() })
	e.tell()
	return err
}

// listen asks for the events of a page or frame, puts page.js into its documents, and
// lets it run.
func (e *engine) listen(session target.SessionID) pending[cdp.Empty] {
	send(e.conn, session, page.Enable, page.EnableParams{})
	send(e.conn, session, page.SetInterceptFileChooserDialog, page.SetInterceptFileChooserDialogParams{Enabled: true})
	send(e.conn, session, page.AddScriptToEvaluateOnNewDocument, page.AddScriptToEvaluateOnNewDocumentParams{
		Source: helpers, WorldName: world, RunImmediately: yes(),
	})
	send(e.conn, session, target.SetAutoAttach, target.SetAutoAttachParams{
		AutoAttach: true, WaitForDebuggerOnStart: true, Flatten: yes(),
		Filter: target.Filter{{Type: "iframe"}, {Type: "worker"}, {Exclude: true}},
	})
	return e.overhear(session)
}

// overhear asks for the requests and errors of a page, frame or worker and lets it run.
func (e *engine) overhear(session target.SessionID) pending[cdp.Empty] {
	send(e.conn, session, network.Enable, network.EnableParams{})
	send(e.conn, session, log.Enable, cdp.Empty{})
	send(e.conn, session, runtime.Enable, cdp.Empty{})
	return send(e.conn, session, runtime.RunIfWaitingForDebugger, cdp.Empty{})
}

// shut closes tabs and returns when they are gone.
func (e *engine) shut(ctx context.Context, tabs []target.ID) error {
	for _, id := range tabs {
		e.change(id, func(t *tab) { t.closing = true })
		send(e.conn, "", target.CloseTarget, target.CloseTargetParams{TargetID: id})
	}
	for {
		e.mu.Lock()
		open := slices.ContainsFunc(e.tabs, func(t *tab) bool { return slices.Contains(tabs, t.id) })
		e.mu.Unlock()
		if !open {
			return nil
		}
		select {
		case <-e.news:
		case <-e.lost:
			return errLost
		case <-ctx.Done():
			return context.Cause(ctx)
		}
	}
}

// count returns how many tabs are open.
func (e *engine) count() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return len(e.tabs)
}

// others returns the tabs besides one.
func (e *engine) others(than target.ID) []target.ID {
	e.mu.Lock()
	defer e.mu.Unlock()
	var found []target.ID
	for _, t := range e.tabs {
		if t.id != than {
			found = append(found, t.id)
		}
	}
	return found
}

// shows reports whether a page of a site is open.
func (e *engine) shows(site string) bool {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.open(site)
}
