package browser

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"net/url"
	"slices"
	"strings"

	"github.com/chromedp/cdproto/fetch"
	"github.com/chromedp/cdproto/network"
	"github.com/chromedp/cdproto/page"
	"github.com/chromedp/cdproto/storage"
	"github.com/chromedp/cdproto/target"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

// longAddress is where an address gets too long for [security.ParseAddress]. Pages use
// such addresses to hand data to each other.
const longAddress = 4096

var errNotAsked = errors.New("nobody can allow another site")

// held is a request for a new document that waits until its site is allowed. Nothing was
// sent to the site yet.
type held struct {
	id      fetch.RequestID
	network network.RequestID
	session target.SessionID
	url     string
}

// isWeb reports whether an address is one of the web.
func isWeb(address string) bool {
	return strings.HasPrefix(address, "http://") || strings.HasPrefix(address, "https://")
}

// siteOf returns the site of a document, or "" for one that comes from no site, such as
// an empty page.
func siteOf(address string) string {
	u, err := url.Parse(strings.TrimPrefix(address, "blob:"))
	if err != nil || !isWeb(u.Scheme+"://") {
		return ""
	}
	site := url.URL{Scheme: u.Scheme, Host: u.Host}
	parsed, err := security.ParseAddress(site.String())
	if err != nil {
		return site.String()
	}
	return parsed.Site()
}

// allowed reports whether a tab may go to a site without a question, because it was
// allowed a moment ago or is open.
func (e *engine) allowed(t *tab, site string) bool {
	return site == "" || t.granted[site] || e.open(site)
}

func (e *engine) open(site string) bool {
	return slices.ContainsFunc(e.tabs, func(t *tab) bool { return t.site == site })
}

// paused decides about a request for a document. It is held when the page itself goes to
// another site.
func (e *engine) paused(s *session, event fetch.EventRequestPaused) {
	t, address := s.tab, event.Request.URL
	site := siteOf(address)
	if t == nil || event.FrameID != t.frame() || site != "" && e.allowed(t, site) {
		send(e.conn, s.id, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: event.RequestID})
		return
	}
	t.held = append(t.held, held{id: event.RequestID, network: event.NetworkID, session: s.id, url: address})
}

// serviceWorker lets a service worker run while a page of its site is open. It could
// answer for the site in place of the network, which nobody would be asked about.
func (e *engine) serviceWorker(s *session, address string) {
	site := siteOf(address)
	switch {
	case site == "":
		e.release(s.id)
	case e.open(site):
		e.overhear(s.id)
	default:
		e.forget(site)
	}
}

// left clears up after the last page of a site.
func (e *engine) left(site string) {
	if site != "" && !e.open(site) {
		e.forget(site)
	}
}

func (e *engine) forget(site string) {
	if len(e.tabs) > 0 {
		send(e.conn, e.tabs[0].session, storage.ClearDataForOrigin, storage.ClearDataForOriginParams{
			Origin: site, StorageTypes: string(storage.TypeServiceWorkers),
		})
	}
}

// leave empties a tab that shows what it must not show.
func (e *engine) leave(t *tab, notice string) {
	e.notices.add(notice)
	send(e.conn, t.session, page.Navigate, page.NavigateParams{URL: "about:blank"})
}

// permit asks whether the page may go to an address, unless its site can't be allowed.
func (a *action) permit(address security.Address) error {
	if err := checkHost(a.ctx, address); err != nil {
		return err
	}
	if a.approve == nil {
		return errNotAsked
	}
	a.limit.pause()
	defer a.limit.resume()
	return a.approve(a.ctx, address)
}

// checkHost refuses the name of a link-local address. The browser looks the name up again,
// so what it really connected to is checked as well when the answer is there.
func checkHost(ctx context.Context, address security.Address) error {
	u, err := url.Parse(address.Site())
	if err != nil {
		return err
	}
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", u.Hostname())
	if err != nil {
		// A proxy may know the name.
		return nil
	}
	for _, addr := range found {
		if err := security.CheckIP(addr); err != nil {
			return err
		}
	}
	return nil
}

// decide answers what a tab holds back.
func (a *action) decide(t sight) error {
	for _, h := range t.held {
		site := siteOf(h.url)
		if !a.granted(t.id, site) {
			refusal := a.judge(h.url)
			if err := a.ctx.Err(); err != nil {
				return context.Cause(a.ctx)
			}
			if refusal != nil {
				a.refuse(t, h, refusal)
				continue
			}
		}
		a.e.change(t.id, func(t *tab) {
			t.granted[site] = true
			t.held = slices.DeleteFunc(t.held, func(other held) bool { return other.id == h.id })
		})
		send(a.e.conn, h.session, fetch.ContinueRequest, fetch.ContinueRequestParams{RequestID: h.id})
	}
	return nil
}

func (a *action) granted(id target.ID, site string) bool {
	granted := false
	a.e.change(id, func(t *tab) { granted = site != "" && a.e.allowed(t, site) })
	return granted
}

func (a *action) judge(raw string) error {
	if len(raw) > longAddress {
		raw = siteOf(raw)
	}
	address, err := security.ParseAddress(raw)
	if err != nil {
		return err
	}
	return a.permit(address)
}

// refuse ends a held request. The page before it stays.
func (a *action) refuse(t sight, h held, refusal error) {
	send(a.e.conn, h.session, fetch.FailRequest, fetch.FailRequestParams{
		RequestID: h.id, ErrorReason: network.ErrorReasonAborted,
	})
	a.e.change(t.id, func(t *tab) {
		t.held = slices.DeleteFunc(t.held, func(other held) bool { return other.id == h.id })
	})
	a.refused = refusal
	a.e.note(fmt.Sprintf("The page wanted to go to %s, which was not allowed.", quoteURL(h.url)))
}

// outside knows the sites on other computers that something in the browser came from.
type outside struct {
	// old came before the last call of Open, and counts until its page is there.
	old, recent map[string]bool
	// doubts are hosts that have to be looked up, by site.
	doubts map[string]string
}

// add notes that something came from an address, over a connection to remote. It returns
// an error when remote is a link-local address.
func (o *outside) add(address, remote string) error {
	addr, err := netip.ParseAddr(strings.Trim(remote, "[]"))
	if err == nil && security.CheckIP(addr) != nil {
		return security.CheckIP(addr)
	}
	if err == nil && !addr.Unmap().IsLoopback() {
		o.mark(siteOf(address))
		return nil
	}
	// The connection may only lead to a proxy on this computer.
	o.doubt(address)
	return nil
}

func (o *outside) mark(site string) {
	if o.recent == nil {
		o.recent = map[string]bool{}
	}
	o.recent[site] = true
}

func (o *outside) doubt(address string) {
	u, err := url.Parse(address)
	if err != nil {
		o.mark(quoteURL(address))
		return
	}
	switch u.Scheme {
	case "ws":
		u.Scheme = "http"
	case "wss":
		u.Scheme = "https"
	}
	if isThisComputer(u.Hostname()) {
		return
	}
	if o.doubts == nil {
		o.doubts = map[string]string{}
	}
	o.doubts[siteOf(u.String())] = u.Hostname()
}

// isThisComputer reports whether a name always means this computer.
func isThisComputer(host string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	if addr, err := netip.ParseAddr(host); err == nil {
		return addr.Unmap().IsLoopback()
	}
	return host == "localhost" || strings.HasSuffix(host, ".localhost")
}

// renew starts a new page. What came before counts until settled is called.
func (o *outside) renew() {
	for site := range o.recent {
		if o.old == nil {
			o.old = map[string]bool{}
		}
		o.old[site] = true
	}
	o.recent = nil
}

func (o *outside) settled() { o.old = nil }

// elsewhere returns the sites on other computers.
func (e *engine) elsewhere(ctx context.Context) []string {
	e.mu.Lock()
	doubts := e.outside.doubts
	e.outside.doubts = nil
	e.mu.Unlock()
	// What a call that was cancelled does not look up would count as outside for good.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), answerLimit)
	defer cancel()
	found := map[string]bool{}
	for site, host := range doubts {
		found[site] = !leadsHere(ctx, host)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	for site, outside := range found {
		if outside {
			e.outside.mark(site)
		}
	}
	var sites []string
	for _, known := range []map[string]bool{e.outside.old, e.outside.recent} {
		for site := range known {
			sites = append(sites, site)
		}
	}
	slices.Sort(sites)
	return slices.Compact(sites)
}

func leadsHere(ctx context.Context, host string) bool {
	found, err := net.DefaultResolver.LookupNetIP(ctx, "ip", host)
	return err == nil && len(found) > 0 &&
		!slices.ContainsFunc(found, func(addr netip.Addr) bool { return !addr.Unmap().IsLoopback() })
}
