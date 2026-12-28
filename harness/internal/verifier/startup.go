package verifier

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

const (
	startupLimit        = 90 * time.Second
	startupPoll         = 250 * time.Millisecond
	startupSettle       = 500 * time.Millisecond
	startupOutputBytes  = 64 << 10
	startupMaxRedirects = 5
)

// Startup is a web project's dev server command, without a port.
type Startup struct {
	manager  string
	portArgs func(port string) []string
}

// StartupResult is the outcome of [CheckStartup]. Skipped says why the app could
// not be checked. It is empty when Result holds a pass or a failure.
type StartupResult struct {
	Result
	Skipped string
}

type devServer struct {
	subcommands []string
	portArgs    func(port string) []string
}

func longPort(port string) []string { return []string{"--port", port} }

var devServers = map[string]devServer{
	"next":  {subcommands: []string{"dev"}, portArgs: func(port string) []string { return []string{"-p", port} }},
	"vite":  {subcommands: []string{"dev", "serve"}, portArgs: func(port string) []string { return []string{"--port", port, "--strictPort"} }},
	"astro": {subcommands: []string{"dev"}, portArgs: longPort},
	"nuxt":  {subcommands: []string{"dev"}, portArgs: longPort},
}

// ResolveStartup finds the dev server of a web project: a dev script in
// package.json that runs only Next.js, Vite, Astro or Nuxt. Other scripts are
// left alone, because muxon can't tell which port they would use.
func ResolveStartup(workspaceRoot string) (Startup, bool) {
	pkg, ok := readPackage(workspaceRoot)
	if !ok {
		return Startup{}, false
	}
	server, ok := parseDevScript(pkg.Scripts["dev"])
	if !ok {
		return Startup{}, false
	}
	return Startup{manager: packageManager(workspaceRoot), portArgs: server.portArgs}, true
}

func parseDevScript(script string) (devServer, bool) {
	if strings.ContainsAny(script, "&|;<>`$") {
		return devServer{}, false
	}
	words := strings.Fields(script)
	for len(words) > 0 && (words[0] == "cross-env" || strings.Contains(words[0], "=")) {
		words = words[1:]
	}
	if len(words) == 0 {
		return devServer{}, false
	}
	server, ok := devServers[words[0]]
	if !ok {
		return devServer{}, false
	}
	if len(words) == 1 || strings.HasPrefix(words[1], "-") {
		return server, words[0] == "next" || words[0] == "vite"
	}
	for _, name := range server.subcommands {
		if words[1] == name {
			return server, true
		}
	}
	return devServer{}, false
}

func (s Startup) argv(port string) []string {
	argv := []string{s.manager, "run", "dev"}
	if s.manager == "npm" {
		argv = append(argv, "--")
	}
	return append(argv, s.portArgs(port)...)
}

// CheckStartup starts the dev server on a free port and requests its home page.
// It fails when the server exits, answers with a server error, or does not
// answer in time. The server is stopped before CheckStartup returns. The error
// is non-nil only when ctx ends.
func CheckStartup(ctx context.Context, workspaceRoot string, startup Startup, scrubKeys []string) (StartupResult, error) {
	port, err := freePort()
	if err != nil {
		return StartupResult{Skipped: "no free port: " + err.Error()}, nil
	}
	return checkServer(ctx, workspaceRoot, startup.argv(port), port, scrubKeys, startupLimit)
}

func checkServer(ctx context.Context, dir string, argv []string, port string, scrubKeys []string, limit time.Duration) (StartupResult, error) {
	started := time.Now()
	address := "http://localhost:" + port + "/"
	output := subproc.NewTail(startupOutputBytes)
	finish := func(problem string) StartupResult {
		res := StartupResult{Result: Result{Command: argv, Passed: problem == "", DurationMS: time.Since(started).Milliseconds()}}
		if problem != "" {
			res.ExitCode = 1
			res.Excerpt = fmt.Sprintf("Startup check: %s ran the app, and %s\n%s", strings.Join(argv, " "), problem, excerptOutput(output.String(), excerptLines))
		}
		return res
	}
	proc, err := subproc.Start(argv, subproc.Options{
		Dir: dir, ScrubKeys: scrubKeys, Output: output,
		Env: []string{"PORT=" + port, "BROWSER=none", "TERM=dumb", "NO_COLOR=1"},
	})
	if err != nil {
		return finish("it could not start: " + err.Error()), nil
	}
	defer proc.Stop()

	limitCtx, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	client := startupClient()
	defer client.CloseIdleConnections()
	poll := time.NewTicker(startupPoll)
	defer poll.Stop()
	for {
		select {
		case <-proc.Done():
			if serverAlreadyRunning(output.String()) {
				return StartupResult{Skipped: "a dev server is already running in this folder"}, nil
			}
			code, _ := proc.Exited()
			return finish(fmt.Sprintf("the server exited with code %d before it answered.", code)), nil
		case <-limitCtx.Done():
			if ctx.Err() != nil {
				return StartupResult{}, ctx.Err()
			}
			return finish(fmt.Sprintf("%s did not answer within %s.", address, limit)), nil
		case <-poll.C:
			status, err := requestStatus(limitCtx, client, address)
			if err != nil {
				continue
			}
			select {
			case <-proc.Done():
				continue
			case <-time.After(startupSettle):
			}
			if status >= http.StatusInternalServerError {
				return finish(fmt.Sprintf("GET %s returned %d.", address, status)), nil
			}
			return finish(""), nil
		}
	}
}

func startupClient() *http.Client {
	return &http.Client{
		Transport: &http.Transport{Proxy: nil},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if len(via) >= startupMaxRedirects || req.URL.Host != via[0].URL.Host {
				return http.ErrUseLastResponse
			}
			return nil
		},
	}
}

func requestStatus(ctx context.Context, client *http.Client, address string) (int, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return 0, err
	}
	req.Header.Set("Accept", "text/html")
	resp, err := client.Do(req)
	if err != nil {
		return 0, err
	}
	return resp.StatusCode, resp.Body.Close()
}

// serverAlreadyRunning recognizes Next.js, which allows one dev server per folder.
func serverAlreadyRunning(output string) bool {
	return strings.Contains(output, "Another next dev server is already running") ||
		strings.Contains(output, "is another instance of next dev running")
}

func freePort() (string, error) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return "", err
	}
	addr, ok := listener.Addr().(*net.TCPAddr)
	if err := listener.Close(); err != nil {
		return "", err
	}
	if !ok {
		return "", errors.New("unexpected listener address")
	}
	return strconv.Itoa(addr.Port), nil
}
