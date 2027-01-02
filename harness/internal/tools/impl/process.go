package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

const (
	processStartWait   = 10 * time.Second
	processQuietPeriod = 1500 * time.Millisecond
	processMaxReadWait = 30
)

// Process is the tool that runs servers, watchers and apps in the background.
type Process struct {
	set *process.Set
	// lasting is set when the processes of set go on after the goal.
	lasting bool
	secrets []secret.Secret
	// changes notices what each process does to files. What the start changed can be
	// undone. Later changes are only noted, because the edits of the model can be among
	// them.
	changes map[*process.Process]*fileChanges
}

// NewProcess creates the tool for the processes in set. lasting says that they go on
// after the goal, so that the model stops those that nobody needs. secrets are as for
// [NewShell].
func NewProcess(set *process.Set, lasting bool, secrets ...secret.Secret) *Process {
	return &Process{set: set, lasting: lasting, secrets: secrets, changes: map[*process.Process]*fileChanges{}}
}

// Name implements [tools.Tool].
func (*Process) Name() string { return "process" }

// Spec implements [tools.Tool].
func (p *Process) Spec() tools.Spec {
	end := "All processes stop when the goal ends. "
	if p.lasting {
		end = "It goes on after the goal, and the user sees its output, so also start what the user asks you to run. Stop what you only needed yourself. "
	}
	return tools.Spec{
		Name: "process",
		Description: "Run a server, watcher or app in the background. start needs argv, one word per item, like " +
			`["npm","run","dev"], and returns the first output. read returns the latest output by name; stop ends it. ` +
			end + "The user may have to approve a start" + secretsAsInShell(p.secrets),
		Parameters: withSecrets(`{"type":"object","properties":{"action":{"type":"string","enum":["start","read","stop"]},"name":{"type":"string"},"argv":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string"},"wait_seconds":{"type":"integer","minimum":0,"maximum":30}},"required":["action"]}`, p.secrets),
	}
}

type processArgs struct {
	Action      string   `json:"action"`
	Name        string   `json:"name"`
	Argv        []string `json:"argv"`
	Cwd         string   `json:"cwd"`
	WaitSeconds int      `json:"wait_seconds"`
	Secrets     []string `json:"secrets"`
}

// Run implements [tools.Tool].
func (p *Process) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a processArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "process", `invalid process args: argv is a list of words, like ["npm","run","dev"]`), nil
	}
	switch a.Action {
	case "start":
		return p.start(ctx, env, a), nil
	case "read":
		return p.read(ctx, env, a), nil
	case "stop":
		return p.stop(env, a), nil
	default:
		return tools.Fail(env, "process", "action must be start, read or stop"), nil
	}
}

func (p *Process) start(ctx context.Context, env *tools.Env, a processArgs) tools.Result {
	name := strings.TrimSpace(a.Name)
	if name == "" && len(a.Argv) > 0 {
		name = path.Base(strings.ReplaceAll(a.Argv[0], `\`, "/"))
	}
	if err := p.set.Room(name); err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	opt, err := prepareCommand(ctx, env, a.Cwd, a.Argv, a.Secrets)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	if env.Checkpoints != nil {
		env.Checkpoints.BeforeCommand(ctx)
	}
	changes := watchFiles(env)
	proc, err := p.set.Start(name, a.Argv, opt)
	if err != nil {
		return tools.Fail(env, "process", startError(a.Argv, err))
	}
	p.changes[proc] = changes
	settle(ctx, proc, processStartWait)
	changes.record(ctx)
	return report(env, proc)
}

func (p *Process) read(ctx context.Context, env *tools.Env, a processArgs) tools.Result {
	proc, err := p.find(a.Name)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	if wait := min(a.WaitSeconds, processMaxReadWait); wait > 0 {
		select {
		case <-proc.Done():
		case <-ctx.Done():
		case <-time.After(time.Duration(wait) * time.Second):
		}
	}
	p.noteChanges(env, proc)
	res := report(env, proc)
	res.Live = proc.Info().Live()
	return res
}

func (p *Process) stop(env *tools.Env, a processArgs) tools.Result {
	proc, err := p.find(a.Name)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	if !proc.Info().Live() {
		return report(env, proc)
	}
	proc.Stop()
	p.noteChanges(env, proc)
	return report(env, proc)
}

// noteChanges notes what proc did to files since the last look in this goal.
func (p *Process) noteChanges(env *tools.Env, proc *process.Process) {
	if changes, ok := p.changes[proc]; ok {
		changes.note()
		return
	}
	p.changes[proc] = watchFiles(env)
}

// find returns the named process. Without a name it returns the only one that runs, or
// the only one there is.
func (p *Process) find(name string) (*process.Process, error) {
	all := p.set.List()
	if name = strings.TrimSpace(name); name == "" {
		for _, candidates := range [][]*process.Process{p.set.Live(), all} {
			if len(candidates) == 1 {
				return candidates[0], nil
			}
		}
	}
	names := make([]string, len(all))
	for i, proc := range all {
		if names[i] = proc.Info().Name; names[i] == name {
			return proc, nil
		}
	}
	if len(all) == 0 {
		return nil, fmt.Errorf("no process is running")
	}
	return nil, fmt.Errorf("no process named %q; known: %s", name, strings.Join(names, ", "))
}

// Pause stops the processes for a check of the work, until [Process.Resume].
func (p *Process) Pause() { p.set.Pause() }

// Resume starts the processes again after a check. What the check did to files is not
// taken for their work.
func (p *Process) Resume() {
	clear(p.changes)
	p.set.Resume()
}

// settle waits until the process has printed something and gone quiet, has
// exited, or limit has passed.
func settle(ctx context.Context, proc *process.Process, limit time.Duration) {
	deadline := time.After(limit)
	tick := time.NewTicker(processQuietPeriod)
	defer tick.Stop()
	var last int64
	for {
		select {
		case <-proc.Done():
			return
		case <-ctx.Done():
			return
		case <-deadline:
			return
		case <-tick.C:
			_, now := proc.OutputFrom(last)
			if now > 0 && now == last {
				return
			}
			last = now
		}
	}
}

// report says what proc does and shows its output. What a process loaded from the web
// taints each goal that sees it, also one that did not start it.
func report(env *tools.Env, proc *process.Process) tools.Result {
	info := proc.Info()
	noteWeb(env, info.Argv)
	text := commandOutput(proc.Output())
	if text == "" {
		text = "(no output yet)"
	}
	switch {
	case info.State == process.Exited && info.Code != 0:
		return tools.Fail(env, "process", fmt.Sprintf("%s exited with code %d\n%s", info.Name, info.Code, text))
	case info.State == process.Exited:
		return tools.OK(env, "process", fmt.Sprintf("%s exited with code 0\n%s", info.Name, text), 0, 0)
	case info.State == process.Stopped && info.ByUser:
		return tools.OK(env, "process", fmt.Sprintf("%s was stopped by the user; start it again only if they ask for it\n%s", info.Name, text), 0, 0)
	case info.State == process.Stopped:
		return tools.OK(env, "process", fmt.Sprintf("%s stopped\n%s", info.Name, text), 0, 0)
	default:
		return tools.OK(env, "process", fmt.Sprintf("%s is running\n%s", info.Name, text), 0, 0)
	}
}
