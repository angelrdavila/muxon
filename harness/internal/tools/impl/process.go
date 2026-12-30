package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"path"
	"sort"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	maxProcesses       = 4
	processStartWait   = 10 * time.Second
	processQuietPeriod = 1500 * time.Millisecond
	processMaxReadWait = 30
)

// Process is the tool that runs servers and watchers in the background. Call
// StopAll when the session ends.
type Process struct {
	running map[string]*managedProcess
}

type managedProcess struct {
	proc    *subproc.Process
	output  *subproc.Tail
	command string
	// changes makes what the start changed undoable. Later changes are only noted,
	// because the edits of the model can be among them.
	changes *fileChanges
}

// NewProcess creates the background process tool.
func NewProcess() *Process {
	return &Process{running: make(map[string]*managedProcess)}
}

// Name implements [tools.Tool].
func (*Process) Name() string { return "process" }

// Spec implements [tools.Tool].
func (*Process) Spec() tools.Spec {
	return tools.Spec{
		Name: "process",
		Description: "Run a server or watcher in the background. start needs argv, one word per item, like " +
			`["npm","run","dev"], and returns the first output. read returns the latest output by name; stop ends it. ` +
			"All processes stop when the work is checked and when the goal ends. The user may have to approve a start",
		Parameters: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["start","read","stop"]},"name":{"type":"string"},"argv":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string"},"wait_seconds":{"type":"integer","minimum":0,"maximum":30}},"required":["action"]}`),
	}
}

type processArgs struct {
	Action      string   `json:"action"`
	Name        string   `json:"name"`
	Argv        []string `json:"argv"`
	Cwd         string   `json:"cwd"`
	WaitSeconds int      `json:"wait_seconds"`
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
	active := 0
	for other, managed := range p.running {
		if _, exited := managed.proc.Exited(); exited {
			continue
		}
		if other == name {
			return tools.Fail(env, "process", fmt.Sprintf("%q is already running (%s); stop it first or use another name", name, managed.command))
		}
		active++
	}
	if active >= maxProcesses {
		return tools.Fail(env, "process", fmt.Sprintf("at most %d processes can run; stop one first", maxProcesses))
	}
	dir, err := prepareCommand(ctx, env, a.Cwd, a.Argv)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	if env.Checkpoints != nil {
		env.Checkpoints.BeforeCommand(ctx)
	}
	managed := &managedProcess{
		output:  subproc.NewTail(shellCaptureBytes),
		command: tools.FormatCommand(a.Argv),
		changes: watchFiles(env),
	}
	managed.proc, err = subproc.Start(a.Argv, commandOptions(env, dir, managed.output))
	if err != nil {
		return tools.Fail(env, "process", startError(a.Argv, err))
	}
	p.running[name] = managed
	managed.settle(ctx, processStartWait)
	managed.changes.record(ctx)
	return managed.report(env, name)
}

func (p *Process) read(ctx context.Context, env *tools.Env, a processArgs) tools.Result {
	name, managed, err := p.find(a.Name)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	if wait := min(a.WaitSeconds, processMaxReadWait); wait > 0 {
		select {
		case <-managed.proc.Done():
		case <-ctx.Done():
		case <-time.After(time.Duration(wait) * time.Second):
		}
	}
	managed.changes.note()
	return managed.report(env, name)
}

func (p *Process) stop(env *tools.Env, a processArgs) tools.Result {
	name, managed, err := p.find(a.Name)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	managed.proc.Stop()
	managed.changes.note()
	delete(p.running, name)
	return tools.OK(env, "process", fmt.Sprintf("%s stopped\n%s", name, commandOutput(managed.output.String())), 0, 0)
}

// find returns the named process. Without a name it returns the only one.
func (p *Process) find(name string) (string, *managedProcess, error) {
	name = strings.TrimSpace(name)
	names := make([]string, 0, len(p.running))
	for known := range p.running {
		names = append(names, known)
	}
	sort.Strings(names)
	if name == "" && len(names) == 1 {
		name = names[0]
	}
	if managed, ok := p.running[name]; ok {
		return name, managed, nil
	}
	if len(names) == 0 {
		return "", nil, fmt.Errorf("no process is running; processes stop when the work is checked")
	}
	return "", nil, fmt.Errorf("no process named %q; known: %s", name, strings.Join(names, ", "))
}

// StopAll kills every process and forgets them.
func (p *Process) StopAll() {
	for name, managed := range p.running {
		managed.proc.Stop()
		delete(p.running, name)
	}
}

// settle waits until the process has printed something and gone quiet, has
// exited, or limit has passed.
func (m *managedProcess) settle(ctx context.Context, limit time.Duration) {
	deadline := time.After(limit)
	tick := time.NewTicker(processQuietPeriod)
	defer tick.Stop()
	last := ""
	for {
		select {
		case <-m.proc.Done():
			return
		case <-ctx.Done():
			return
		case <-deadline:
			return
		case <-tick.C:
			current := m.output.String()
			if current != "" && current == last {
				return
			}
			last = current
		}
	}
}

func (m *managedProcess) report(env *tools.Env, name string) tools.Result {
	text := commandOutput(m.output.String())
	if text == "" {
		text = "(no output yet)"
	}
	code, exited := m.proc.Exited()
	switch {
	case !exited:
		return tools.OK(env, "process", fmt.Sprintf("%s is running\n%s", name, text), 0, 0)
	case code != 0:
		return tools.Fail(env, "process", fmt.Sprintf("%s exited with code %d\n%s", name, code, text))
	default:
		return tools.OK(env, "process", fmt.Sprintf("%s exited with code 0\n%s", name, text), 0, 0)
	}
}
