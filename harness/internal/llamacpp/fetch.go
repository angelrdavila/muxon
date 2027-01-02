package llamacpp

import (
	"bufio"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"hash"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

const (
	listLimit = 30 * time.Second
	maxList   = 16 << 20
	// idleLimit is how long a download may stand still before muxon connects again.
	idleLimit = time.Minute
	// maxTries is how often muxon connects again without getting a single byte.
	maxTries = 5
)

// web gets files from other computers.
type web struct {
	client *http.Client
	// pause is the time before the second try. It doubles with each other one.
	pause time.Duration
}

func newWeb() web {
	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.ResponseHeaderTimeout = idleLimit
	return web{client: &http.Client{Transport: transport}, pause: time.Second}
}

func (web) hub() string { return strings.TrimRight(cmp.Or(os.Getenv("HF_ENDPOINT"), hubURL), "/") }

// get asks for link. The token of the user for Hugging Face goes nowhere else.
func (w web) get(ctx context.Context, link string, header http.Header) (*http.Response, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, link, nil)
	if err != nil {
		return nil, err
	}
	for name, values := range header {
		req.Header[name] = values
	}
	req.Header.Set("User-Agent", "muxon")
	if token := os.Getenv("HF_TOKEN"); token != "" && w.atHub(req.URL) {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	return w.client.Do(req)
}

func (w web) atHub(u *url.URL) bool {
	hub, err := url.Parse(w.hub())
	return err == nil && hub.Scheme == u.Scheme && hub.Host == u.Host
}

// statusError describes an answer that is not a file. reason is what the site says.
func statusError(resp *http.Response, reason string) error {
	reason = strings.TrimRight(cmp.Or(reason, resp.Header.Get("X-Error-Message"), resp.Status), ". ")
	host := resp.Request.URL.Host
	switch resp.StatusCode {
	case http.StatusUnauthorized, http.StatusForbidden:
		return fmt.Errorf("%s refused: %s. The model does not exist, or it needs an account: accept its terms on its page, and set HF_TOKEN if it is at Hugging Face", host, reason)
	default:
		return fmt.Errorf("%s answered: %s", host, reason)
	}
}

// download puts the files of a model below the folder into, which is one of [folder], and
// returns the first of them.
func (w web) download(ctx context.Context, d download, into string, report func(Progress)) (string, error) {
	root, err := folder(into)
	if err != nil {
		return "", err
	}
	files := d.files
	if d.projector != nil {
		files = append(files[:len(files):len(files)], *d.projector)
	}
	total := d.size()
	var before int64
	var first string
	for _, f := range files {
		dest := filepath.Join(root, d.folder, localFolder(strings.Split(f.path, "/")))
		if !inside(root, dest) {
			return "", fmt.Errorf("%s is not a name for a file", f.path)
		}
		first = cmp.Or(first, dest)
		size, err := w.fetch(ctx, request{link: d.link(f.path), dest: dest, size: f.size, sha256: f.sha256, model: true}, func(done, all int64) {
			if len(files) == 1 {
				total = max(total, all)
			}
			report(Progress{Name: d.name, Done: before + done, Total: total})
		})
		if err != nil {
			return "", fmt.Errorf("download %s: %w", d.name, err)
		}
		before += size
	}
	return first, nil
}

// request is one file to get. size and sha256 are empty when they are not known.
type request struct {
	link, dest string
	size       int64
	sha256     string
	// model is set for a file that has to be a model.
	model bool
}

// fetch puts a file at r.dest and returns its size. It goes on where a connection broke. If
// the checksum is known, it also goes on where an earlier call stopped.
func (w web) fetch(ctx context.Context, r request, report func(done, total int64)) (int64, error) {
	if info, err := os.Stat(r.dest); err == nil && r.size > 0 && info.Size() == r.size {
		return r.size, nil
	}
	if err := os.MkdirAll(filepath.Dir(r.dest), 0o755); err != nil {
		return 0, err
	}
	p, err := openPart(r)
	if err != nil {
		return 0, err
	}
	defer p.close()
	for try := 1; ; try++ {
		before := p.done
		err := w.fetchRest(ctx, r, p, report)
		if err == nil {
			break
		}
		if ctx.Err() != nil {
			return 0, context.Cause(ctx)
		}
		var broken brokenError
		if !errors.As(err, &broken) {
			return 0, err
		}
		if p.done > before {
			try = 1
		}
		if try >= maxTries {
			return 0, err
		}
		select {
		case <-ctx.Done():
			return 0, context.Cause(ctx)
		case <-time.After(w.pause << (try - 1)):
		}
	}
	return p.done, p.finish(r)
}

// brokenError is a failure that may be over at the next try.
type brokenError struct{ error }

func (e brokenError) Unwrap() error { return e.error }

var errIdle = errors.New("no data came for a minute")

// fetchRest asks for what p does not have yet.
func (w web) fetchRest(ctx context.Context, r request, p *part, report func(done, total int64)) error {
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	idle := time.AfterFunc(idleLimit, func() { cancel(errIdle) })
	defer idle.Stop()
	header := http.Header{}
	if p.done > 0 {
		header.Set("Range", fmt.Sprintf("bytes=%d-", p.done))
		if p.version != "" {
			header.Set("If-Range", p.version)
		}
	}
	resp, err := w.get(ctx, r.link, header)
	if err != nil {
		return brokenError{errors.Join(err, idleCause(ctx))}
	}
	defer resp.Body.Close()
	if err := p.accept(resp); err != nil {
		return err
	}
	p.version = cmp.Or(strongTag(resp.Header.Get("ETag")), resp.Header.Get("Last-Modified"))
	total := r.size
	if resp.ContentLength >= 0 {
		total = p.done + resp.ContentLength
	}
	body := bufio.NewReaderSize(resp.Body, 256<<10)
	if r.model && p.done == 0 {
		if start, _ := body.Peek(len(ggufMagic)); string(start) != ggufMagic {
			return fmt.Errorf("%s: %w, but %s", r.link, errNotGGUF, cmp.Or(resp.Header.Get("Content-Type"), "something else"))
		}
	}
	err = p.fill(body, func() {
		idle.Reset(idleLimit)
		report(p.done, total)
	})
	if err != nil {
		return errors.Join(err, idleCause(ctx))
	}
	if total > 0 && p.done < total {
		return brokenError{fmt.Errorf("the connection ended after %d of %d bytes", p.done, total)}
	}
	return nil
}

func idleCause(ctx context.Context) error {
	if cause := context.Cause(ctx); errors.Is(cause, errIdle) {
		return cause
	}
	return nil
}

func startsAt(resp *http.Response, at int64) bool {
	return strings.HasPrefix(resp.Header.Get("Content-Range"), "bytes "+strconv.FormatInt(at, 10)+"-")
}

// strongTag returns a tag that names these exact bytes, or "".
func strongTag(tag string) string {
	if strings.HasPrefix(tag, "W/") {
		return ""
	}
	return tag
}

// part is a file that is not complete yet.
type part struct {
	file *os.File
	path string
	hash hash.Hash
	done int64
	// version names the bytes that the site had at the last answer.
	version string
	// keep is set when a later call can go on with the file.
	keep bool
}

func openPart(r request) (*part, error) {
	p := &part{path: r.dest + ".part", hash: sha256.New(), keep: r.sha256 != ""}
	var err error
	if !p.keep {
		p.file, err = os.CreateTemp(filepath.Dir(r.dest), filepath.Base(r.dest)+".*.part")
		if err == nil {
			p.path = p.file.Name()
		}
		return p, err
	}
	if p.file, err = os.OpenFile(p.path, os.O_RDWR|os.O_CREATE, 0o644); err != nil {
		return nil, err
	}
	if p.done, err = io.Copy(p.hash, p.file); err != nil {
		p.close()
		return nil, err
	}
	return p, nil
}

// accept returns an error if resp does not go on where p ends. It empties p for an answer
// that starts at the beginning.
func (p *part) accept(resp *http.Response) error {
	switch code := resp.StatusCode; {
	case code == http.StatusPartialContent && startsAt(resp, p.done):
		return nil
	case code == http.StatusOK:
		return p.restart()
	case code == http.StatusPartialContent, code == http.StatusRequestedRangeNotSatisfiable:
		if err := p.restart(); err != nil {
			return err
		}
		return brokenError{statusError(resp, "")}
	case code >= 500, code == http.StatusTooManyRequests, code == http.StatusRequestTimeout:
		return brokenError{statusError(resp, "")}
	default:
		return statusError(resp, "")
	}
}

// fill adds everything in body, and calls wrote after each piece.
func (p *part) fill(body io.Reader, wrote func()) error {
	for buf := make([]byte, 256<<10); ; {
		n, err := body.Read(buf)
		if n > 0 {
			if err := p.write(buf[:n]); err != nil {
				return err
			}
			wrote()
		}
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return brokenError{err}
		}
	}
}

func (p *part) restart() error {
	p.done = 0
	p.hash.Reset()
	if err := p.file.Truncate(0); err != nil {
		return err
	}
	_, err := p.file.Seek(0, io.SeekStart)
	return err
}

func (p *part) write(b []byte) error {
	if _, err := p.file.Write(b); err != nil {
		p.keep = false
		return err
	}
	p.hash.Write(b)
	p.done += int64(len(b))
	return nil
}

// finish checks the file and gives it its name.
func (p *part) finish(r request) error {
	if sum := hex.EncodeToString(p.hash.Sum(nil)); r.sha256 != "" && !strings.EqualFold(sum, r.sha256) {
		p.keep = false
		return fmt.Errorf("%s is damaged: its checksum is %s, not %s. Try again", r.link, sum, r.sha256)
	}
	if err := p.file.Close(); err != nil {
		return err
	}
	p.file = nil
	if err := os.Chmod(p.path, 0o644); err != nil {
		return err
	}
	if err := os.Rename(p.path, r.dest); err != nil {
		return err
	}
	p.path = ""
	return nil
}

// close removes the file, unless it is finished or a later call can use it.
func (p *part) close() {
	if p.file != nil {
		_ = p.file.Close()
	}
	if p.path != "" && !p.keep {
		_ = os.Remove(p.path)
	}
}
