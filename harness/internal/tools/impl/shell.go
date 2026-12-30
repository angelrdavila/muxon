package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"
	"unicode"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

const (
	shellDefaultTimeout = 2 * time.Minute
	shellMaxTimeout     = 10 * time.Minute
	shellCaptureBytes   = 64 << 10
	shellModelBytes     = 8 << 10
	shellModelLines     = 100
)

var ansiEscape = regexp.MustCompile("\x1b(?:\\[[0-?]*[ -/]*[@-~]|\\][^\x07\x1b]*(?:\x07|\x1b\\\\)|[@-Z\\\\-_])")

type shellTool struct{}

// NewShell creates the tool that runs one command in the workspace.
func NewShell() tools.Tool { return &shellTool{} }

func (shellTool) Name() string { return "shell" }

func (shellTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "shell",
		Description: "Run one program and wait for it to exit, for example to install packages or build. " +
			`argv is a list with one word per item, like ["npm","install"]. No pipes, && or cd; use cwd for a subdirectory. ` +
			"Not for editing files, or for servers and other programs that keep running. The user may have to approve it",
		Parameters: json.RawMessage(`{"type":"object","properties":{"argv":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":1,"maximum":600}},"required":["argv"]}`),
	}
}

type shellArgs struct {
	Argv           []string `json:"argv"`
	Cwd            string   `json:"cwd"`
	TimeoutSeconds int      `json:"timeout_seconds"`
}

func (shellTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a shellArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "shell", `invalid shell args: argv is a list of words, like ["npm","install"]`), nil
	}
	dir, err := prepareCommand(ctx, env, a.Cwd, a.Argv, env.ApproveCommand)
	if err != nil {
		return tools.Fail(env, "shell", err.Error()), nil
	}
	timeout := shellDefaultTimeout
	if a.TimeoutSeconds > 0 {
		timeout = min(time.Duration(a.TimeoutSeconds)*time.Second, shellMaxTimeout)
	}

	if env.Checkpoints != nil {
		env.Checkpoints.BeforeCommand(ctx)
	}
	changes := watchFiles(env)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output := subproc.NewTail(shellCaptureBytes)
	code, err := subproc.RunTo(runCtx, a.Argv, commandOptions(env, dir, output))
	if err != nil && code == 0 {
		return tools.Fail(env, "shell", startError(a.Argv, err)), nil
	}
	changes.record(ctx)

	text := commandOutput(output.String())
	switch {
	case ctx.Err() != nil:
		return tools.Fail(env, "shell", "cancelled\n"+text), nil
	case errors.Is(err, context.DeadlineExceeded):
		return tools.Fail(env, "shell", fmt.Sprintf("stopped after %s without exiting; set timeout_seconds (at most %d) if it needs longer\n%s",
			timeout, int(shellMaxTimeout.Seconds()), text)), nil
	case err != nil:
		return tools.Fail(env, "shell", err.Error()+"\n"+text), nil
	case code != 0:
		return tools.Fail(env, "shell", fmt.Sprintf("exit code %d\n%s", code, text)), nil
	}
	return tools.OK(env, "shell", "exit code 0\n"+text, 0, 0), nil
}

// prepareCommand checks a model command and gets it approved with approve. It returns
// the absolute directory to run in.
func prepareCommand(ctx context.Context, env *tools.Env, cwd string, argv []string, approve func(ctx context.Context, dir string, argv []string) error) (string, error) {
	if !env.Trusted {
		return "", errors.New("workspace is not trusted")
	}
	if env.BenchmarkPolicy.Enabled() {
		return "", errors.New("commands are disabled in benchmark mode")
	}
	if err := security.CheckCommand(argv); err != nil {
		return "", err
	}
	dir, err := tools.ResolveWorkspacePath(env.Workspace, commandPlace(cwd))
	if err != nil {
		return "", err
	}
	if err := approve(ctx, commandPlace(cwd), argv); err != nil {
		return "", err
	}
	if env.Session != nil {
		env.Session.CommandsRun++
		if fetchesWeb(argv) {
			env.Session.Tainted = true
		}
	}
	return dir, nil
}

// commandPlace is the directory of a command as the user sees it.
func commandPlace(cwd string) string { return filepath.ToSlash(filepath.Clean(cwd)) }

var webURL = regexp.MustCompile(`(?i)https?://[^\s"']+`)

// fetchesWeb reports whether argv names a web address on another machine, whose
// content the model may then read.
func fetchesWeb(argv []string) bool {
	for _, arg := range argv {
		for _, raw := range webURL.FindAllString(arg, -1) {
			parsed, err := url.Parse(raw)
			if err != nil {
				return true
			}
			host := strings.ToLower(parsed.Hostname())
			if host != "localhost" && !net.ParseIP(host).IsLoopback() {
				return true
			}
		}
	}
	return false
}

func commandOptions(env *tools.Env, dir string, output io.Writer) subproc.Options {
	return subproc.Options{Dir: dir, ScrubKeys: env.ScrubKeys, Env: []string{"TERM=dumb", "NO_COLOR=1"}, Output: output}
}

func startError(argv []string, err error) string {
	if len(argv) == 1 && strings.ContainsAny(argv[0], " \t") {
		return fmt.Sprintf(`could not start %q: give each word its own argv item, like ["npm","install"]`, argv[0])
	}
	return "could not start: " + err.Error()
}

const earlierOutput = "...[earlier output not shown]\n"

// plainOutput turns what a program wrote for a terminal into text without escape codes
// and control characters.
func plainOutput(raw string) string {
	text := ansiEscape.ReplaceAllString(strings.ToValidUTF8(raw, "\uFFFD"), "")
	text = strings.ReplaceAll(strings.ReplaceAll(text, "\r\n", "\n"), "\r", "\n")
	return strings.TrimSpace(strings.Map(func(r rune) rune {
		if unicode.IsControl(r) && r != '\n' && r != '\t' {
			return -1
		}
		return r
	}, text))
}

// commandOutput returns the end of a command's output, where errors usually are.
func commandOutput(text string) string {
	text = plainOutput(text)
	lines := strings.Split(text, "\n")
	cut := len(lines) > shellModelLines
	if cut {
		text = strings.Join(lines[len(lines)-shellModelLines:], "\n")
	}
	if len(text) > shellModelBytes {
		cut = true
		text = strings.ToValidUTF8(text[len(text)-shellModelBytes:], "")
	}
	if cut {
		return earlierOutput + text
	}
	return text
}

// fileChanges notices files that a command changed without the edit tools, so
// that the change is verified and reported like any other.
type fileChanges struct {
	env    *tools.Env
	before map[string]string
	err    error
}

func watchFiles(env *tools.Env) *fileChanges {
	before, err := env.Workspace.Files()
	return &fileChanges{env: env, before: before, err: err}
}

// record compares the workspace with the last look, notes the difference and makes it
// undoable. A workspace that can't be read counts as changed.
func (c *fileChanges) record(ctx context.Context) {
	created, changed, err := c.next()
	if err != nil || len(created)+len(changed) > 0 {
		c.env.Workspace.NoteMutation()
	}
	if all := slices.Concat(changed, created); slices.ContainsFunc(all, security.IsIgnoreFile) {
		// Files that only stopped being ignored look created. Undo must not delete them.
		created, changed = nil, all
	}
	c.saveCheckpoint(ctx, created, changed, err)
}

// next returns the files that were created and otherwise changed since the last look,
// and notes the tests and protected files among them.
func (c *fileChanges) next() (created, changed []string, err error) {
	after, err := c.env.Workspace.Files()
	before, failed := c.before, errors.Join(c.err, err)
	c.before, c.err = after, err
	if failed != nil {
		return nil, nil, failed
	}
	for name, stamp := range after {
		switch old, existed := before[name]; {
		case !existed:
			created = append(created, name)
		case old != stamp:
			changed = append(changed, name)
		}
	}
	for name := range before {
		if _, ok := after[name]; !ok {
			changed = append(changed, name)
		}
	}
	sort.Strings(created)
	sort.Strings(changed)
	for _, name := range changed {
		test := c.env.TestPaths.Match(name) && !c.env.Session.HasCandidateTest(name)
		if test || verifier.ProtectedConfigPath(name) {
			c.env.Session.NoteProtectedFileChange(name)
		}
		if test {
			c.env.Session.SetProtectedTestEdit()
		}
	}
	for _, name := range created {
		if c.env.TestPaths.Match(name) {
			c.env.Session.NoteCandidateTestFile(name)
		}
	}
	return created, changed, nil
}

// saveCheckpoint makes the command's changes undoable. The command already ran,
// so a failure is only logged.
func (c *fileChanges) saveCheckpoint(ctx context.Context, created, changed []string, listErr error) {
	if c.env.Checkpoints == nil {
		return
	}
	if err := c.env.Checkpoints.AfterCommand(ctx, created, changed, listErr); err != nil {
		slog.Warn("could not save a command's changes for undo", "err", err)
	}
}
