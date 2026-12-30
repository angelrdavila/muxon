package browser

import (
	"context"
	"maps"
	"net/url"
	"slices"
	"strconv"
	"time"

	"github.com/chromedp/cdproto/browser"
	"github.com/chromedp/cdproto/cdp"
	jsonv2 "github.com/chromedp/cdproto/cdp/jsonv2"
	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/inspector"
	"github.com/chromedp/cdproto/log"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/runtime"
	"github.com/chromedp/cdproto/target"
)

// background are the requests that a page can be quiet with.
var background = []network.ResourceType{
	network.ResourceTypeEventSource, network.ResourceTypeWebSocket, network.ResourceTypePing,
	network.ResourceTypePrefetch, network.ResourceTypeCSPViolationReport,
}

type reaction struct {
	method string
	run    func(*engine, *session, jsonv2.Value)
}

func on[E any](event cdp.Event[E], react func(*engine, *session, E)) reaction {
	return reaction{string(event.Method), func(e *engine, s *session, params jsonv2.Value) {
		if payload, ok := decode(event, params); ok {
			react(e, s, payload)
		}
	}}
}

var reactions = byMethod(
	on(target.AttachedToTarget, (*engine).attached),
	on(target.DetachedFromTarget, (*engine).detached),
	on(inspector.TargetCrashed, (*engine).pageCrashed),
	on(page.FrameNavigated, (*engine).navigated),
	on(page.NavigatedWithinDocument, (*engine).moved),
	on(page.FrameStartedLoading, func(e *engine, s *session, event page.EventFrameStartedLoading) {
		e.loading(s, event.FrameID, true)
	}),
	on(page.FrameStoppedLoading, func(e *engine, s *session, event page.EventFrameStoppedLoading) {
		e.loading(s, event.FrameID, false)
	}),
	on(page.FrameRequestedNavigation, (*engine).wanted),
	on(page.JavascriptDialogOpening, (*engine).dialog),
	on(page.FileChooserOpened, (*engine).fileChooser),
	on(page.WindowOpen, (*engine).windowOpen),
	on(browser.DownloadWillBegin, (*engine).download),
	on(fetch.RequestPaused, (*engine).paused),
	on(network.RequestWillBeSent, (*engine).requested),
	on(network.ResponseReceived, (*engine).answered),
	on(network.LoadingFinished, func(e *engine, s *session, event network.EventLoadingFinished) {
		e.finish(s, event.RequestID)
	}),
	on(network.LoadingFailed, (*engine).failed),
	on(network.WebSocketCreated, func(e *engine, _ *session, event network.EventWebSocketCreated) {
		e.outside.doubt(event.URL)
	}),
	on(network.WebTransportCreated, func(e *engine, _ *session, event network.EventWebTransportCreated) {
		e.outside.doubt(event.URL)
	}),
	on(runtime.ExecutionContextCreated, (*engine).placeMade),
	on(runtime.ExecutionContextDestroyed, (*engine).placeGone),
	on(runtime.ExecutionContextsCleared, func(_ *engine, s *session, _ runtime.EventExecutionContextsCleared) {
		clear(s.worlds)
	}),
	on(runtime.ConsoleAPICalled, (*engine).logged),
	on(runtime.ExceptionThrown, (*engine).thrown),
	on(log.EntryAdded, (*engine).reported),
)

func byMethod(list ...reaction) map[string]reaction {
	known := make(map[string]reaction, len(list))
	for _, r := range list {
		known[r.method] = r
	}
	return known
}

// handle takes in an event.
func (e *engine) handle(session target.SessionID, method string, params jsonv2.Value) {
	react, known := reactions[method]
	if !known {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	if s := e.sessions[session]; s != nil {
		react.run(e, s, params)
		e.tell()
	}
}

func (e *engine) attached(parent *session, event target.EventAttachedToTarget) {
	info := event.TargetInfo
	s := &session{
		id: event.SessionID, kind: info.Type, parent: parent.id, tab: parent.tab,
		worlds: map[cdp.FrameID]place{}, requests: map[network.RequestID]request{},
	}
	e.sessions[s.id] = s
	switch info.Type {
	case "page":
		e.newTab(s, info)
	case "iframe":
		e.listen(s.id)
	case "service_worker":
		e.serviceWorker(s, info.URL)
	default:
		e.overhear(s.id)
	}
}

func (e *engine) newTab(s *session, info *target.Info) {
	t := &tab{id: info.TargetID, session: s.id, granted: map[string]bool{}, active: time.Now()}
	switch {
	case e.making && info.OpenerID == "":
		s.tab = t
		e.strange[t.id] = t
	case e.visible && (info.OpenerID == "" || e.foreign[info.OpenerID]):
		e.ignore(t.id, s.id)
	default:
		s.tab = t
		e.tabs = append(e.tabs, t)
		e.notices.add("A new tab opened. It is the current one now.")
		go func() { _ = e.watch(context.Background(), t.id, t.session) }()
	}
}

func (e *engine) detached(_ *session, event target.EventDetachedFromTarget) {
	s := e.sessions[event.SessionID]
	if s == nil {
		return
	}
	delete(e.sessions, s.id)
	e.drop(s.id)
	if s.kind != "page" {
		return
	}
	delete(e.strange, s.tab.id)
	i := slices.IndexFunc(e.tabs, func(t *tab) bool { return t.id == s.tab.id })
	if i < 0 {
		return
	}
	wasCurrent := i == len(e.tabs)-1
	e.tabs = slices.Delete(e.tabs, i, i+1)
	switch {
	case len(e.tabs) == 0 && !e.making:
		// A browser without a window can keep running, but nobody could use it.
		go func() { _ = e.stop() }()
	case wasCurrent && !s.tab.closing:
		e.notices.add("The tab was closed. The one before it is the current one now.")
	}
	e.left(s.tab.site)
}

func (e *engine) pageCrashed(s *session, _ inspector.EventTargetCrashed) {
	if s.kind == "page" {
		s.tab.crashed = true
	}
}

// navigated takes in the new document of a tab.
func (e *engine) navigated(s *session, event page.EventFrameNavigated) {
	if s.kind != "page" || event.Frame.ParentID != "" {
		return
	}
	t, frame := s.tab, event.Frame
	site := siteOf(frame.URL)
	allowed := e.allowed(t, site)
	before := t.site
	t.url, t.site, t.loader = frame.URL+frame.URLFragment, site, frame.LoaderID
	t.lost = frame.UnreachableURL
	t.granted, t.held, t.coming, t.crashed, t.stuck = map[string]bool{}, nil, "", false, false
	maps.DeleteFunc(s.requests, func(_ network.RequestID, r request) bool { return r.loader != frame.LoaderID })
	e.left(before)
	if !allowed {
		e.leave(t, "The page went to "+quoteURL(frame.URL)+" without being allowed to. It was left.")
	}
}

// moved takes in a new address of the same document.
func (e *engine) moved(s *session, event page.EventNavigatedWithinDocument) {
	if s.kind == "page" && event.FrameID == s.tab.frame() {
		s.tab.url = event.URL
	}
}

func (e *engine) loading(s *session, frame cdp.FrameID, loading bool) {
	if s.kind == "page" && frame == s.tab.frame() {
		s.tab.loading, s.tab.active = loading, time.Now()
		if !loading {
			s.tab.coming = ""
		}
	}
}

// wanted tells about addresses that belong to another program, such as mailto:.
func (e *engine) wanted(s *session, event page.EventFrameRequestedNavigation) {
	u, err := url.Parse(event.URL)
	if err == nil && event.Reason != page.ClientNavigationReasonInitialFrameNavigation &&
		!slices.Contains([]string{"", "http", "https", "about", "blob", "data", "javascript"}, u.Scheme) {
		e.notices.add("The page wanted to open " + quoteURL(event.URL) + ", which is not allowed.")
	}
}

func (e *engine) dialog(s *session, event page.EventJavascriptDialogOpening) {
	accept := event.Type == page.DialogTypeAlert || event.Type == page.DialogTypeBeforeunload
	send(e.conn, s.id, page.HandleJavaScriptDialog, page.HandleJavaScriptDialogParams{Accept: accept})
	switch {
	case event.Type == page.DialogTypeBeforeunload:
		e.notices.add("The page asked whether to leave it. It was left.")
	case accept:
		e.notices.add("The page showed an alert, which was closed: " + quote(event.Message))
	default:
		e.notices.add("The page showed a " + plainWord(string(event.Type)) + ", which was dismissed: " + quote(event.Message))
	}
}

func (e *engine) fileChooser(*session, page.EventFileChooserOpened) {
	e.notices.add("The page asked for a file. Choosing files is not possible.")
}

func (e *engine) windowOpen(_ *session, event page.EventWindowOpen) {
	if !event.UserGesture {
		e.notices.add("The page tried to open " + quoteURL(event.URL) + " in a new tab without a click, which browsers block.")
	}
}

func (e *engine) download(_ *session, event browser.EventDownloadWillBegin) {
	e.notices.add("The page started a download of " + quote(event.SuggestedFilename) + ", which was refused. Downloads are not possible.")
}

// request returns a request that runs. The one for the document of a frame can start in
// the session around the frame and end in the one of the frame.
func (e *engine) request(s *session, id network.RequestID) (request, bool) {
	if r, known := s.requests[id]; known || s.tab == nil {
		return r, known
	}
	for _, other := range e.sessions {
		if r, known := other.requests[id]; known && other.tab == s.tab {
			return r, true
		}
	}
	return request{}, false
}

func (e *engine) finish(s *session, id network.RequestID) {
	delete(s.requests, id)
	if s.tab == nil {
		return
	}
	s.tab.active = time.Now()
	for _, other := range e.sessions {
		if other.tab == s.tab {
			delete(other.requests, id)
		}
	}
}

func (e *engine) requested(s *session, event network.EventRequestWillBeSent) {
	if event.RedirectResponse != nil {
		e.came(s, event.RedirectResponse)
	}
	if slices.Contains(background, event.Type) || !isWeb(event.Request.URL) {
		return
	}
	r := request{method: event.Request.Method, url: event.Request.URL, loader: event.LoaderID}
	// The browser itself asks for the icon of a site. The page does not wait for it.
	r.own = event.Type == network.ResourceTypeOther && event.Initiator != nil && event.Initiator.Type == network.InitiatorTypeOther
	r.ignored = r.own
	s.requests[event.RequestID] = r
	if s.tab == nil {
		return
	}
	s.tab.active = time.Now()
	if s.kind == "page" && event.Type == network.ResourceTypeDocument && event.FrameID == s.tab.frame() {
		s.tab.coming = event.RequestID
	}
}

func (e *engine) answered(s *session, event network.EventResponseReceived) {
	e.came(s, event.Response)
	if r, _ := e.request(s, event.RequestID); event.Response.Status >= 400 && !r.own {
		e.problems.add("request: " + plainWord(r.method) + " " + quoteURL(event.Response.URL) +
			" failed with " + strconv.FormatInt(event.Response.Status, 10))
	}
}

// came notes where a response came from.
func (e *engine) came(s *session, response *network.Response) {
	if !isWeb(response.URL) {
		return
	}
	if response.FromServiceWorker {
		e.outside.doubt(response.URL)
		return
	}
	if err := e.outside.add(response.URL, response.RemoteIPAddress); err != nil && s.tab != nil {
		e.leave(s.tab, "The page loaded something from "+quoteURL(response.URL)+". It was left: "+err.Error()+".")
	}
}

func (e *engine) failed(s *session, event network.EventLoadingFailed) {
	r, known := e.request(s, event.RequestID)
	e.finish(s, event.RequestID)
	if s.tab != nil {
		s.tab.held = slices.DeleteFunc(s.tab.held, func(h held) bool { return h.network == event.RequestID })
	}
	if s.tab != nil && s.tab.coming == event.RequestID {
		s.tab.coming = ""
	}
	if !known || r.own || event.Canceled {
		return
	}
	reason := event.ErrorText
	switch {
	case event.CorsErrorStatus != nil:
		reason = "blocked by CORS, " + string(event.CorsErrorStatus.CorsError)
	case event.BlockedReason != "":
		reason = "blocked, " + string(event.BlockedReason)
	}
	e.problems.add(failedRequest(r.method, r.url, reason))
}

func failedRequest(method, url, reason string) string {
	return "request: " + plainWord(method) + " " + quoteURL(url) + " failed: " + plainWord(reason)
}

func (e *engine) placeMade(s *session, event runtime.EventExecutionContextCreated) {
	var about struct {
		FrameID cdp.FrameID `json:"frameId"`
	}
	if event.Context.Name == world && jsonv2.Unmarshal(event.Context.AuxData, &about) == nil {
		s.worlds[about.FrameID] = place{id: event.Context.ID, unique: event.Context.UniqueID}
	}
}

func (e *engine) placeGone(s *session, event runtime.EventExecutionContextDestroyed) {
	maps.DeleteFunc(s.worlds, func(_ cdp.FrameID, p place) bool { return p.unique == event.ExecutionContextUniqueID })
}
