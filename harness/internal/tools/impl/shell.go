package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/url"
	"path/filepath"
	"regexp"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

const (
	shellDefaultTimeout = 2 * time.Minute
	shellMaxTimeout     = 10 * time.Minute
	shellCaptureBytes   = 64 << 10
	shellModelBytes     = 8 << 10
	shellModelLines     = 100
)

type shellTool struct{ secrets []secret.Secret }

// NewShell creates the tool that runs one command in the workspace. The model learns the names
// of secrets that commands can get.
func NewShell(secrets ...secret.Secret) tools.Tool { return &shellTool{secrets} }

func (shellTool) Name() string { return "shell" }

func (t shellTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "shell",
		Description: "Run one program and wait for it to exit, for example to install packages or build. " +
			`argv is a list with one word per item, like ["npm","install"]. No pipes, && or cd; use cwd for a subdirectory. ` +
			"Not for servers or for editing files. The user may have to approve it" + aboutSecrets(t.secrets),
		Parameters: withSecrets(`{"type":"object","properties":{"argv":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string"},"timeout_seconds":{"type":"integer","minimum":1,"maximum":600}},"required":["argv"]}`, t.secrets),
	}
}

type shellArgs struct {
	Argv           []string `json:"argv"`
	Cwd            string   `json:"cwd"`
	TimeoutSeconds int      `json:"timeout_seconds"`
	Secrets        []string `json:"secrets"`
}

func (shellTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a shellArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "shell", `invalid shell args: argv is a list of words, like ["npm","install"]`), nil
	}
	opt, err := prepareCommand(ctx, env, a.Cwd, a.Argv, a.Secrets)
	if err != nil {
		return tools.Fail(env, "shell", err.Error()), nil
	}
	timeout := shellDefaultTimeout
	if a.TimeoutSeconds > 0 {
		timeout = min(time.Duration(a.TimeoutSeconds)*time.Second, shellMaxTimeout)
	}
	release, err := env.TakeTurn.Wait(ctx, a.Argv, timeout)
	if err != nil {
		return tools.Fail(env, "shell", "cancelled before it started"), nil
	}
	defer release()

	if env.Checkpoints != nil {
		env.Checkpoints.BeforeCommand(ctx)
	}
	changes := watchFiles(env)
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	output := subproc.NewTail(shellCaptureBytes)
	opt.Output = output
	code, err := subproc.RunTo(runCtx, a.Argv, opt)
	if err != nil && code == 0 {
		return tools.Fail(env, "shell", startError(a.Argv, err)), nil
	}
	changes.record(ctx)

	text := commandOutput(output.String())
	switch {
	case ctx.Err() != nil:
		return tools.Fail(env, "shell", "cancelled\n"+text), nil
	case errors.Is(err, context.DeadlineExceeded):
		return tools.Fail(env, "shell", fmt.Sprintf("stopped after %s because it did not exit, so it is no longer running. If it is a server or watcher, start it with process instead. Otherwise set timeout_seconds (at most %d)\n%s",
			timeout, int(shellMaxTimeout.Seconds()), text)), nil
	case err != nil:
		return tools.Fail(env, "shell", err.Error()+"\n"+text), nil
	case code != 0:
		return tools.Fail(env, "shell", fmt.Sprintf("exit code %d\n%s", code, text)), nil
	}
	return tools.OK(env, "shell", "exit code 0\n"+text, 0, 0), nil
}

// prepareCommand checks a model command and gets it approved, with the secrets that it names.
// It returns how to run it. A command with secrets runs without what the .env of the project
// set, which could load code into the program or send its requests elsewhere.
func prepareCommand(ctx context.Context, env *tools.Env, cwd string, argv, names []string) (subproc.Options, error) {
	var none subproc.Options
	if !env.Trusted {
		return none, errors.New("workspace is not trusted")
	}
	if env.BenchmarkPolicy.Enabled() {
		return none, errors.New("commands are disabled in benchmark mode")
	}
	if err := security.CheckCommand(argv); err != nil {
		return none, err
	}
	secrets, err := commandSecrets(env, names)
	if err != nil {
		return none, err
	}
	if cwd == "" {
		cwd = "."
	}
	dir, err := tools.ResolveWorkspacePath(env.Workspace, cwd)
	if err != nil {
		return none, err
	}
	if err := env.ApproveCommand(ctx, filepath.ToSlash(filepath.Clean(cwd)), argv, secretNames(secrets)...); err != nil {
		return none, err
	}
	values, err := secretVariables(secrets)
	if err != nil {
		return none, err
	}
	if env.Session != nil {
		env.Session.CommandsRun++
	}
	noteWeb(env, argv)
	scrub := env.ScrubKeys
	if len(secrets) > 0 {
		scrub = slices.Concat(scrub, config.FromDotEnv())
	}
	return subproc.Options{
		Dir: dir, ScrubKeys: scrub, Env: slices.Concat([]string{"TERM=dumb", "NO_COLOR=1"}, env.CommandEnv, values), Yield: true,
	}, nil
}

// noteWeb taints the goal when argv can load content from the web.
func noteWeb(env *tools.Env, argv []string) {
	if fetchesWeb(argv) {
		env.Session.Taint()
	}
}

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

func startError(argv []string, err error) string {
	if len(argv) == 1 && strings.ContainsAny(argv[0], " \t") {
		return fmt.Sprintf(`could not start %q: give each word its own argv item, like ["npm","install"]`, argv[0])
	}
	return "could not start: " + err.Error()
}

// commandOutput returns the end of a command's output, where errors usually are.
func commandOutput(text string) string {
	text = mask.Text(strings.TrimSpace(subproc.PlainText(text)))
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
		return "...[earlier output not shown]\n" + text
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

// record notes what changed since the last look and makes it undoable. It is for a
// command that was the only one to change files since then.
func (c *fileChanges) record(ctx context.Context) {
	created, changed, err := c.note()
	if err == nil && slices.ContainsFunc(slices.Concat(changed, created), security.IsIgnoreFile) {
		// Files that only stopped being ignored look created. Undo must not delete them.
		created, changed = nil, slices.Concat(changed, created)
	}
	c.saveCheckpoint(ctx, created, changed, err)
}

// note compares the workspace with the last look and notes the difference. A
// workspace that can't be read counts as changed.
func (c *fileChanges) note() (created, changed []string, err error) {
	after, err := c.env.Workspace.Files()
	if err != nil || c.err != nil {
		c.env.Workspace.NoteMutation()
		unread := errors.Join(c.err, err)
		c.before, c.err = after, err
		return nil, nil, unread
	}
	for name, stamp := range after {
		switch old, existed := c.before[name]; {
		case !existed:
			created = append(created, name)
		case old != stamp:
			changed = append(changed, name)
		}
	}
	for name := range c.before {
		if _, ok := after[name]; !ok {
			changed = append(changed, name)
		}
	}
	all := slices.Concat(changed, created)
	if len(all) > 0 {
		c.env.Workspace.NoteMutation(all...)
	}
	sort.Strings(all)
	for _, name := range all {
		if mockup.Named(name) {
			continue
		}
		_, existed := c.before[name]
		test := c.env.TestPaths.Match(name)
		switch {
		case existed && (test || verifier.ProtectedConfigPath(name)):
			c.env.Session.NoteProtectedFileChange(name)
			if test {
				c.env.Session.SetProtectedTestEdit()
			}
		case test:
			c.env.Session.NoteCandidateTestFile(name)
		}
	}
	c.before = after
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
