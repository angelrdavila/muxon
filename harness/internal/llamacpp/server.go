package llamacpp

import (
	"bytes"
	"cmp"
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	// BaseURL is the address of an [Engine] for a client that uses its [Engine.Transport].
	// It names no computer.
	BaseURL = "http://llama.cpp/v1"

	readyLimit = 2 * time.Minute
	readyPause = 50 * time.Millisecond
	askLimit   = 10 * time.Second
	keptOutput = 64 << 10
	// idleSeconds is how long a model stays in memory without work.
	idleSeconds = 900
	maxProblem  = 3
)

// server is a llama-server that runs, with every model of the provider.
type server struct {
	proc *subproc.Process
	out  *subproc.Tail
	base *url.URL
	key  string
	// preset is the file with the models, and models is what it says.
	preset, models string
	names          []string
}

// Start starts the server, unless it runs already. No model is in memory until the first
// request for it.
func (e *Engine) Start(ctx context.Context) error {
	_, err := e.serve(ctx, "")
	return err
}

// Stop stops the server. A later request starts it again.
func (e *Engine) Stop() {
	e.turn <- struct{}{}
	defer func() { <-e.turn }()
	if e.running != nil {
		e.running.stop()
		e.running = nil
	}
}

// serve returns a server that runs and knows model, or any models if that is empty.
func (e *Engine) serve(ctx context.Context, model string) (*server, error) {
	select {
	case e.turn <- struct{}{}:
		defer func() { <-e.turn }()
	case <-ctx.Done():
		return nil, ctx.Err()
	}
	if s := e.running; s != nil {
		if _, exited := s.proc.Exited(); !exited {
			if model == "" || slices.Contains(s.names, model) {
				return s, nil
			}
			inventory, err := e.Inventory()
			if err != nil {
				return nil, err
			}
			return s, s.setModels(ctx, inventory.Models)
		}
		s.stop()
		e.running = nil
	}
	program, err := e.program(ctx, false, func(Progress) {})
	if err != nil {
		return nil, err
	}
	inventory, err := e.Inventory()
	if err != nil {
		return nil, err
	}
	user, err := config.LoadUserConfig()
	if err != nil {
		return nil, fmt.Errorf("read config.toml: %w", err)
	}
	s, err := start(ctx, program, user.LlamaCpp.Args, inventory.Models)
	if err != nil {
		return nil, err
	}
	e.running = s
	return s, nil
}

// start runs program and waits until it answers.
func start(ctx context.Context, program string, args []string, models []Model) (*server, error) {
	port, err := freePort()
	if err != nil {
		return nil, err
	}
	s := &server{
		out:  subproc.NewTail(keptOutput),
		base: &url.URL{Scheme: "http", Host: net.JoinHostPort("127.0.0.1", strconv.Itoa(port))},
		key:  rand.Text(),
	}
	preset, err := os.CreateTemp("", "muxon-llama-*.ini")
	if err != nil {
		return nil, err
	}
	s.preset = preset.Name()
	if err := errors.Join(preset.Close(), s.writeModels(models)); err != nil {
		s.stop()
		return nil, err
	}
	argv := append([]string{
		program, "--host", "127.0.0.1", "--port", strconv.Itoa(port), "--models-preset", s.preset, "--models-max", "1",
		"--sleep-idle-seconds", strconv.Itoa(idleSeconds),
	}, args...)
	s.proc, err = subproc.Start(argv, subproc.Options{
		Dir: filepath.Dir(s.preset), Env: []string{"LLAMA_API_KEY=" + s.key}, Output: s.out,
	})
	if err != nil {
		s.stop()
		return nil, fmt.Errorf("start %s: %w", program, err)
	}
	if err := s.wait(ctx); err != nil {
		s.stop()
		return nil, fmt.Errorf("start %s: %w", program, err)
	}
	return s, nil
}

// freePort returns a port that no program uses now.
func freePort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, err
	}
	return l.Addr().(*net.TCPAddr).Port, l.Close()
}

// wait returns when the server answers, or when it ends.
func (s *server) wait(ctx context.Context) error {
	ctx, cancel := context.WithTimeoutCause(ctx, readyLimit, fmt.Errorf("it did not answer within %s", readyLimit))
	defer cancel()
	for {
		if err := s.ask(ctx, "/v1/models", nil); err == nil {
			return nil
		}
		select {
		case <-s.proc.Done():
			code, _ := s.proc.Exited()
			return fmt.Errorf("it ended with exit code %d: %s", code, cmp.Or(s.problem(0), "it said nothing"))
		case <-ctx.Done():
			return context.Cause(ctx)
		case <-time.After(readyPause):
		}
	}
}

func (s *server) stop() {
	if s.proc != nil {
		_ = s.proc.Stop() // Nothing is left to do about a program that does not end.
	}
	_ = os.Remove(s.preset)
}

// ask sends a request to the server itself. out may be nil.
func (s *server) ask(ctx context.Context, path string, out any) error {
	ctx, cancel := context.WithTimeout(ctx, askLimit)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.base.String()+path, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.key)
	resp, err := direct.RoundTrip(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxList))
	if err != nil {
		return err
	}
	if resp.StatusCode != http.StatusOK {
		return fmt.Errorf("llama-server answered: %s", resp.Status)
	}
	if out == nil {
		return nil
	}
	return json.Unmarshal(body, out)
}

// direct uses no proxy, because the server is on this computer.
var direct = func() *http.Transport {
	t := http.DefaultTransport.(*http.Transport).Clone()
	t.Proxy = nil
	return t
}()

// setModels tells a server that runs which models there are now.
func (s *server) setModels(ctx context.Context, models []Model) error {
	if presetOf(models) == s.models {
		return nil
	}
	if err := s.writeModels(models); err != nil {
		return err
	}
	return s.ask(ctx, "/v1/models?reload=1", nil)
}

func (s *server) writeModels(models []Model) error {
	text := presetOf(models)
	if err := os.WriteFile(s.preset, []byte(text), 0o600); err != nil {
		return err
	}
	s.models, s.names = text, nil
	for _, m := range models {
		s.names = append(s.names, m.Name)
	}
	return nil
}

// presetOf writes the settings of the models in the format of llama-server.
func presetOf(models []Model) string {
	var out strings.Builder
	out.WriteString("version = 1\n\n[*]\nparallel = 1\n")
	for _, m := range models {
		fmt.Fprintf(&out, "\n[%s]\nmodel = %s\nctx-size = %d\n", m.Name, filepath.ToSlash(m.Path), m.Context)
		if m.projector != "" {
			fmt.Fprintf(&out, "mmproj = %s\n", filepath.ToSlash(m.projector))
		}
	}
	return out.String()
}

var (
	errorLine = regexp.MustCompile(`(?m)^(?:\[\d+\]\s*)?[\d.]+\s+E\s+(.+)$`)
	logStart  = regexp.MustCompile(`^(?:\[\d+\]\s*)?[\d.]+\s+[A-Z]\s+`)
)

// problem returns the errors that the server wrote since a position in its output, or else
// the last lines.
func (s *server) problem(since int64) string {
	raw, _ := s.out.From(since)
	text := strings.TrimSpace(subproc.PlainText(string(raw)))
	var found []string
	for _, m := range errorLine.FindAllStringSubmatch(text, -1) {
		if line := strings.TrimSpace(m[1]); !slices.Contains(found, line) {
			found = append(found, line)
		}
	}
	if len(found) > 0 {
		return strings.Join(found[:min(len(found), maxProblem)], "; ")
	}
	lines := strings.Split(lastLines(text, maxProblem), "\n")
	for i, line := range lines {
		lines[i] = logStart.ReplaceAllString(line, "")
	}
	return strings.Join(lines, "; ")
}

// failed reports whether the server could not load a model.
func (s *server) failed(ctx context.Context, model string) bool {
	var list struct {
		Data []struct {
			ID     string
			Status struct{ Failed bool }
		}
	}
	if err := s.ask(ctx, "/v1/models", &list); err != nil {
		return false
	}
	for _, m := range list.Data {
		if m.ID == model {
			return m.Status.Failed
		}
	}
	return false
}

// Transport sends requests for [BaseURL] to the server, and starts it first if needed. A
// failure that another try can't solve becomes an answer that says what is wrong.
func (e *Engine) Transport() http.RoundTripper { return transport{e} }

type transport struct{ engine *Engine }

// RoundTrip implements http.RoundTripper.
func (t transport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Body != nil {
		defer req.Body.Close()
	}
	var body []byte
	if req.Body != nil {
		var err error
		if body, err = io.ReadAll(req.Body); err != nil {
			return nil, err
		}
	}
	var wanted struct{ Model string }
	_ = json.Unmarshal(body, &wanted) // A request without a model needs none.
	ctx := req.Context()
	s, err := t.engine.serve(ctx, wanted.Model)
	if err != nil {
		if ctx.Err() != nil {
			return nil, err
		}
		return refusal(req, err.Error()), nil
	}
	out := req.Clone(ctx)
	out.URL.Scheme, out.URL.Host, out.Host = s.base.Scheme, s.base.Host, ""
	out.Header.Set("Authorization", "Bearer "+s.key)
	if req.Body != nil {
		out.Body = io.NopCloser(bytes.NewReader(body))
	}
	_, since := s.out.From(math.MaxInt64)
	resp, err := direct.RoundTrip(out)
	if err != nil || resp.StatusCode < 500 || wanted.Model == "" || !s.failed(ctx, wanted.Model) {
		return resp, err
	}
	resp.Body.Close()
	return refusal(req, fmt.Sprintf("llama.cpp can't load %s: %s", wanted.Model, s.problem(since))), nil
}

// refusal is an answer that no client tries again. Its type is the one of a muxon-server that
// refuses a request, so the user sees only the message.
func refusal(req *http.Request, message string) *http.Response {
	body, _ := json.Marshal(map[string]any{"error": map[string]string{"type": "muxon_server_error", "message": message}})
	return &http.Response{
		Status: "400 Bad Request", StatusCode: http.StatusBadRequest, Proto: "HTTP/1.1", ProtoMajor: 1, ProtoMinor: 1,
		Header: http.Header{"Content-Type": {"application/json"}}, Body: io.NopCloser(bytes.NewReader(body)),
		ContentLength: int64(len(body)), Request: req,
	}
}
