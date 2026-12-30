package impl

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"time"
	"unicode"
	"unicode/utf8"

	"golang.org/x/net/html/charset"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	fetchTimeout      = 30 * time.Second
	fetchLookup       = 3 * time.Second
	fetchMaxDownload  = 5 << 20
	fetchModelBytes   = 16 << 10
	fetchErrorBytes   = 2 << 10
	fetchErrorText    = 500
	fetchMaxRedirects = 10
	fetchKeptPages    = 4
	// fetchLittleText is how much text a page has at most that only a script fills.
	fetchLittleText = 200
	strayControls   = 2
)

// fetchTool reads one web address as text. It keeps the latest long pages of a goal, so
// that going on in one neither sends a request nor sees a changed page.
type fetchTool struct {
	dial    func(ctx context.Context, network, address string) (net.Conn, error)
	lookup  func(ctx context.Context, network, host string) ([]netip.Addr, error)
	proxy   func(*http.Request) (*url.URL, error)
	tls     *tls.Config
	timeout time.Duration
	kept    []webPage
}

// webPage is a page as text.
type webPage struct {
	// asked is the address the model gave, and address the one after redirects.
	asked, address security.Address
	status         int
	title, text    string
	// notes tell the model what is missing from text.
	notes []string
	// outside is set when any part of the page came from another computer.
	outside bool
	// refused is set when the user did not allow a site on the way to the page.
	refused bool
}

// NewFetch creates the tool that reads a web address as text.
func NewFetch() tools.Tool { return newFetch(net.DefaultResolver) }

func newFetch(resolver *net.Resolver) *fetchTool {
	dialer := &net.Dialer{Control: security.DenyLinkLocal, Resolver: resolver}
	return &fetchTool{
		dial: dialer.DialContext, lookup: resolver.LookupNetIP,
		proxy: http.ProxyFromEnvironment, timeout: fetchTimeout,
	}
}

func (*fetchTool) Name() string { return "fetch" }

func (*fetchTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "fetch",
		Description: "Read one web address as text: a page, docs, JSON or a raw file. " +
			"A long page is cut and says which start to use to read on. " +
			"It runs no JavaScript and can't sign in. The user may have to approve the site",
		Parameters: json.RawMessage(`{"type":"object","properties":{"url":{"type":"string"},"start":{"type":"integer","minimum":0}},"required":["url"]}`),
	}
}

type fetchArgs struct {
	URL   string `json:"url"`
	Start int    `json:"start"`
}

func (t *fetchTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a fetchArgs
	if err := json.Unmarshal(args, &a); err != nil || a.Start < 0 {
		return tools.Fail(env, "fetch", `invalid fetch args: url is a text, and start a number that an earlier result named`), nil
	}
	if env.BenchmarkPolicy.Enabled() {
		return tools.Fail(env, "fetch", "web addresses are disabled in benchmark mode"), nil
	}
	address, err := security.ParseAddress(a.URL)
	if err != nil {
		return tools.Fail(env, "fetch", err.Error()), nil
	}
	page, ok := t.page(address)
	loaded := a.Start == 0 || !ok
	if loaded {
		page, err = t.load(ctx, env, address)
	}
	if page.outside && env.Session != nil {
		env.Session.Tainted = true
	}
	if err != nil && page.refused {
		return tools.Fail(env, "fetch", err.Error()), nil
	}
	if err != nil {
		return tools.FromWeb("fetch", page.address.String(), false, err.Error()), nil
	}
	if page.status >= http.StatusMultipleChoices {
		part, _ := textPart(page.text, 0, fetchErrorBytes)
		status := strings.TrimSpace(fmt.Sprintf("HTTP %d %s", page.status, http.StatusText(page.status)))
		return tools.FromWeb("fetch", page.address.String(), false, strings.TrimSpace(status+"\n\n"+part)), nil
	}
	if a.Start > 0 && a.Start >= len(page.text) {
		return tools.Fail(env, "fetch", fmt.Sprintf("there is no text from %d on; the page ends at %d", a.Start, len(page.text))), nil
	}
	part, next := textPart(page.text, a.Start, fetchModelBytes)
	if next > 0 {
		t.keep(page)
	}
	res := tools.FromWeb("fetch", page.address.String(), true, page.show(part, a.Start, next))
	res.Live = loaded && !page.outside
	return res, nil
}

// show puts what the model has to know about the page around a part of its text.
func (p webPage) show(part string, start, next int) string {
	var b strings.Builder
	if start == 0 {
		if p.title != "" {
			b.WriteString("Title: " + p.title + "\n")
		}
		if p.address.String() != p.asked.String() {
			b.WriteString("Redirected to: " + p.address.String() + "\n")
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
	}
	b.WriteString(part)
	if next > 0 {
		fmt.Fprintf(&b, "\n\n[Cut here. To read on, call fetch with the same url and start %d. %d of %d bytes are left.]", next, len(p.text)-next, len(p.text))
		return b.String()
	}
	for _, note := range p.notes {
		b.WriteString("\n\n[" + note + "]")
	}
	return strings.TrimPrefix(b.String(), "\n\n")
}

// textPart returns the text from start on, at most limit bytes of it, and where to go
// on, or 0 at the end. The parts of a text put together are the text.
func textPart(text string, start, limit int) (part string, next int) {
	for start > 0 && start < len(text) && !utf8.RuneStart(text[start]) {
		start--
	}
	rest := text[start:]
	if len(rest) <= limit {
		return rest, 0
	}
	end := limit
	for end > 1 && !utf8.RuneStart(rest[end]) {
		end--
	}
	for _, sep := range []string{"\n", " "} {
		if i := strings.LastIndex(rest[:end], sep); i >= limit/2 {
			end = i + 1
			break
		}
	}
	return rest[:end], start + end
}

func pageKey(address security.Address) string {
	key, _, _ := strings.Cut(address.String(), "#")
	return key
}

func (t *fetchTool) page(address security.Address) (webPage, bool) {
	key := pageKey(address)
	for _, page := range slices.Backward(t.kept) {
		if pageKey(page.asked) == key || pageKey(page.address) == key {
			return page, true
		}
	}
	return webPage{}, false
}

func (t *fetchTool) keep(page webPage) {
	t.kept = slices.DeleteFunc(t.kept, func(old webPage) bool { return pageKey(old.asked) == pageKey(page.asked) })
	t.kept = append(t.kept, page)
	if len(t.kept) > fetchKeptPages {
		t.kept = slices.Delete(t.kept, 0, len(t.kept)-fetchKeptPages)
	}
}

// load gets the page at address and follows its redirects. Each site needs approval
// before anything is sent to it. The caller marks the session as tainted afterwards, so
// a redirect is asked about like any other address.
func (t *fetchTool) load(ctx context.Context, env *tools.Env, address security.Address) (webPage, error) {
	page := webPage{asked: address, address: address}
	visit := t.newVisit()
	defer visit.transport.CloseIdleConnections()
	approved := map[string]bool{}
	for range fetchMaxRedirects + 1 {
		if site := page.address.Site(); !approved[site] {
			if err := env.ApproveSite(ctx, page.address); err != nil {
				page.refused = true
				return page, page.redirected(err)
			}
			approved[site] = true
		}
		answer, err := visit.get(ctx, page.address)
		page.outside = visit.outside.Load()
		if err != nil {
			return page, page.redirected(fmt.Errorf("could not read %s: %w", page.address, err))
		}
		if answer.location != "" {
			next, err := page.address.Resolve(answer.location)
			if err != nil {
				return page, fmt.Errorf("%s redirects to an address that can't be opened: %w", page.address, err)
			}
			page.address = next
			continue
		}
		page.status = answer.status
		if err := page.read(answer); err != nil && page.status < http.StatusMultipleChoices {
			return page, page.redirected(fmt.Errorf("could not read %s: %w", page.address, err))
		}
		return page, nil
	}
	return page, fmt.Errorf("%s redirects more than %d times", page.asked, fetchMaxRedirects)
}

// redirected adds to err how the page got to its address.
func (p webPage) redirected(err error) error {
	if p.asked.String() == p.address.String() {
		return err
	}
	return fmt.Errorf("%s redirects to %s: %w", p.asked, p.address, err)
}

// webVisit is one call of the tool, with the redirects it follows.
type webVisit struct {
	tool      *fetchTool
	transport *http.Transport
	// left is the time for requests. Waiting for the user does not count.
	left time.Duration
	// outside is set once another computer was reached.
	outside atomic.Bool
}

func (t *fetchTool) newVisit() *webVisit {
	v := &webVisit{tool: t, left: t.timeout}
	v.transport = &http.Transport{
		Proxy: t.proxy, TLSClientConfig: t.tls.Clone(), ForceAttemptHTTP2: true, MaxResponseHeaderBytes: 1 << 20,
		DialContext: func(ctx context.Context, network, address string) (net.Conn, error) {
			conn, err := t.dial(ctx, network, address)
			if err == nil && !loopback(conn.RemoteAddr()) {
				v.outside.Store(true)
			}
			return conn, err
		},
	}
	return v
}

func loopback(addr net.Addr) bool {
	target, err := netip.ParseAddrPort(addr.String())
	return err == nil && target.Addr().Unmap().IsLoopback()
}

// webAnswer is what a server returned: a redirect to location, or a body.
type webAnswer struct {
	status      int
	location    string
	contentType string
	body        []byte
	// size is the length of the whole body, or -1.
	size int64
	// cut says why body is not the whole one.
	cut string
}

func (v *webVisit) get(ctx context.Context, address security.Address) (webAnswer, error) {
	started := time.Now()
	defer func() { v.left -= time.Since(started) }()
	limited, cancel := context.WithTimeout(ctx, v.left)
	defer cancel()
	req, err := http.NewRequestWithContext(limited, http.MethodGet, address.String(), nil)
	if err != nil {
		return webAnswer{}, err
	}
	req.Header.Set("Accept", "text/markdown, text/html;q=0.9, text/*;q=0.8, */*;q=0.5")
	req.Header.Set("User-Agent", "muxon-fetch/1.0")
	if err := v.checkProxied(req); err != nil {
		return webAnswer{}, err
	}
	resp, err := v.transport.RoundTrip(req)
	if err != nil {
		return webAnswer{}, v.explain(ctx, limited, err)
	}
	defer resp.Body.Close()
	answer := webAnswer{status: resp.StatusCode, contentType: resp.Header.Get("Content-Type"), size: resp.ContentLength}
	switch resp.StatusCode {
	case http.StatusMovedPermanently, http.StatusFound, http.StatusSeeOther, http.StatusTemporaryRedirect, http.StatusPermanentRedirect:
		if answer.location = resp.Header.Get("Location"); answer.location != "" {
			return answer, nil
		}
	}
	if encoding := resp.Header.Get("Content-Encoding"); encoding != "" && !strings.EqualFold(encoding, "identity") {
		return answer, fmt.Errorf("the server compressed the page in a way that fetch can't read (%s)", shortQuote(encoding))
	}
	answer.body, err = io.ReadAll(io.LimitReader(resp.Body, fetchMaxDownload+1))
	switch {
	case ctx.Err() != nil:
		return answer, errors.New("cancelled")
	case len(answer.body) > fetchMaxDownload:
		answer.body = wholeRunes(answer.body[:fetchMaxDownload])
		answer.cut = "Only the first " + byteSize(fetchMaxDownload) + " of the page were read."
	case err != nil && len(answer.body) == 0:
		return answer, v.explain(ctx, limited, err)
	case err != nil:
		answer.body = wholeRunes(answer.body)
		answer.cut = "The end of the page is missing: " + v.explain(ctx, limited, err).Error() + "."
	}
	return answer, nil
}

// checkProxied looks up the name of a page that a proxy will load, because the dialer
// only sees the proxy. A name that only the proxy knows is left to the proxy.
func (v *webVisit) checkProxied(req *http.Request) error {
	proxy, err := v.tool.proxy(req)
	if err != nil || proxy == nil {
		return err
	}
	v.outside.Store(true)
	ctx, cancel := context.WithTimeout(req.Context(), fetchLookup)
	defer cancel()
	addrs, err := v.tool.lookup(ctx, "ip", req.URL.Hostname())
	if err != nil {
		return nil
	}
	for _, addr := range addrs {
		if err := security.CheckIP(addr); err != nil {
			return err
		}
	}
	return nil
}

func (v *webVisit) explain(ctx, limited context.Context, err error) error {
	switch {
	case ctx.Err() != nil:
		return errors.New("cancelled")
	case limited.Err() != nil:
		return fmt.Errorf("the server took longer than %s", v.tool.timeout)
	}
	text := err.Error()
	if len(text) > fetchErrorText {
		text = strings.ToValidUTF8(text[:fetchErrorText], "") + "..."
	}
	return errors.New(text)
}

// read turns the body of an answer into the text of the page.
func (p *webPage) read(answer webAnswer) error {
	mediaType, _, err := mime.ParseMediaType(answer.contentType)
	if err != nil || mediaType == "application/octet-stream" {
		mediaType, _, _ = mime.ParseMediaType(http.DetectContentType(answer.body))
	}
	isHTML := mediaType == "text/html" || mediaType == "application/xhtml+xml"
	text := decodeText(answer.body, answer.contentType, isHTML)
	if binary(text) {
		size := byteSize(int64(len(answer.body)))
		if answer.size >= 0 {
			size = byteSize(answer.size)
		} else if answer.cut != "" {
			size = "more than " + size
		}
		return fmt.Errorf("it is not text, but %s of %s", size, shortQuote(mediaType))
	}
	scripted := false
	if isHTML {
		page := htmlText(text, p.address.String(), fetchMaxDownload)
		p.title, text, scripted = cleanText(page.title), page.text, page.scripted
		p.notes = append(p.notes, page.notes...)
	}
	p.text = strings.Trim(security.RedactSecrets(cleanText(text)), "\n")
	if answer.cut != "" {
		p.notes = append(p.notes, answer.cut)
	}
	switch {
	case scripted && utf8.RuneCountInString(p.text) < fetchLittleText:
		p.notes = append(p.notes, "The page has almost no text. It may need JavaScript, which fetch does not run.")
	case strings.TrimSpace(p.text) == "":
		p.notes = append(p.notes, "The page has no text.")
	}
	return nil
}

var xmlEncoding = regexp.MustCompile(`^\s*<\?xml[^>]*\sencoding\s*=\s*["']([A-Za-z0-9._:-]+)["']`)

// decodeText turns a body into UTF-8. It goes by the byte order mark, the header and
// what the document says about itself, in this order, and otherwise by whether the
// bytes are UTF-8.
func decodeText(body []byte, contentType string, isHTML bool) string {
	encoding, name, certain := charset.DetermineEncoding(body, contentType)
	if !certain && !isHTML {
		encoding, name = nil, ""
		if match := xmlEncoding.FindSubmatch(body[:min(len(body), 1024)]); match != nil {
			encoding, name = charset.Lookup(string(match[1]))
		}
	}
	guessed := encoding == nil || !certain && name == "windows-1252"
	if name == "utf-8" || guessed && utf8.Valid(body) {
		return strings.TrimPrefix(strings.ToValidUTF8(string(body), "\uFFFD"), "\uFEFF")
	}
	if encoding == nil {
		encoding, _ = charset.Lookup("windows-1252")
	}
	text, err := encoding.NewDecoder().Bytes(body)
	if err != nil {
		return strings.ToValidUTF8(string(body), "\uFFFD")
	}
	return strings.TrimPrefix(string(text), "\uFEFF")
}

// wholeRunes drops a character at the end of body that was cut in two.
func wholeRunes(body []byte) []byte {
	for i := len(body) - 1; i >= 0 && i > len(body)-utf8.UTFMax; i-- {
		if utf8.RuneStart(body[i]) {
			if !utf8.FullRune(body[i:]) {
				return body[:i]
			}
			break
		}
	}
	return body
}

// binary reports whether text is the bytes of something else. Every binary format is
// full of control characters, of which text has a few at most.
func binary(text string) bool {
	control := 0
	for i := range len(text) {
		if c := text[i]; c < ' ' && strings.IndexByte("\t\n\r\f\x1b", c) < 0 {
			control++
		}
	}
	return (control-strayControls)*100 > len(text)
}

// cleanText removes characters that a reader does not see but a terminal or a model
// would act on.
func cleanText(text string) string {
	return strings.Map(func(r rune) rune {
		switch {
		case r == '\n' || r == '\t':
			return r
		case unicode.IsControl(r), unicode.Is(unicode.Bidi_Control, r), r >= 0xE0000 && r <= 0xE007F:
			return -1
		}
		return r
	}, subproc.PlainText(text))
}

func byteSize(n int64) string {
	switch {
	case n >= 1<<20:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/(1<<20)), ".0") + " MiB"
	case n >= 1<<10:
		return strings.TrimSuffix(fmt.Sprintf("%.1f", float64(n)/(1<<10)), ".0") + " KiB"
	}
	return fmt.Sprintf("%d bytes", n)
}

// shortQuote shows a word that a server sent.
func shortQuote(word string) string {
	if len(word) > 100 {
		word = word[:100]
	}
	return fmt.Sprintf("%+q", word)
}
