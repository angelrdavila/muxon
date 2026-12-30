package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	// processMoment is how long start waits, so that a program that fails at once is
	// reported.
	processMoment     = 2 * time.Second
	processMaxWait    = 60 * time.Second
	processModelBytes = 16 << 10
)

// ProcessTool runs programs that go on after a tool call. The programs belong to its
// manager and can outlive the goal that the tool was made for.
type ProcessTool struct {
	manager *process.Manager
	changes *fileChanges
}

// NewProcess creates the tool for one goal. Call [ProcessTool.Watch] when the goal starts
// and [ProcessTool.NoteChanges] before it ends.
func NewProcess(manager *process.Manager) *ProcessTool {
	return &ProcessTool{manager: manager}
}

// Watch starts to look for files that the processes of earlier goals change.
func (t *ProcessTool) Watch(env *tools.Env) {
	if len(t.manager.Running()) > 0 {
		t.changes = watchFiles(env)
	}
}

// NoteChanges notes the files that changed while a process ran, so that the goal is
// checked like after any other change. Changes after the first one say nothing about the
// progress of the model, so they don't count as a new state of the workspace.
func (t *ProcessTool) NoteChanges() {
	if t.changes == nil {
		return
	}
	running := len(t.manager.Running()) > 0
	created, changed, err := t.changes.next()
	workspace := t.changes.env.Workspace
	if (err != nil || len(created)+len(changed) > 0) && !workspace.Changed() {
		workspace.NoteMutation()
	}
	if !running {
		t.changes = nil
	}
}

// Name implements [tools.Tool].
func (*ProcessTool) Name() string { return "process" }

// Spec implements [tools.Tool].
func (*ProcessTool) Spec() tools.Spec {
	return tools.Spec{
		Name: "process",
		Description: "Keep a program running in the background, such as a dev server or a watcher. " +
			`start runs argv, a list with one word per item, like ["npm","run","dev"], under a name that you choose, and returns the first output. ` +
			"read returns the output since the last read. With wait_seconds it waits for more. stop ends the process. list shows all of them. " +
			"A process also runs on after the goal, until it is stopped or the session ends. " +
			"Use shell for a program that ends by itself. The user may have to approve start",
		Parameters: json.RawMessage(`{"type":"object","properties":{"action":{"type":"string","enum":["start","read","stop","list"]},"name":{"type":"string"},"argv":{"type":"array","items":{"type":"string"}},"cwd":{"type":"string"},"wait_seconds":{"type":"integer","minimum":0,"maximum":60}},"required":["action"]}`),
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
func (t *ProcessTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a processArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "process", `invalid process args: argv is a list of words, like ["npm","run","dev"]`), nil
	}
	if a.Action == "start" {
		return t.start(ctx, env, a), nil
	}
	defer t.NoteChanges()
	if a.Action == "list" {
		return t.list(env), nil
	}
	if a.Action != "read" && a.Action != "stop" {
		return tools.Fail(env, "process", fmt.Sprintf("unknown action %q; use start, read, stop or list", a.Action)), nil
	}
	p := t.manager.Find(a.Name)
	if p == nil {
		return tools.Fail(env, "process", t.unknown(a.Name)), nil
	}
	if a.Action == "stop" {
		return t.stop(env, p), nil
	}
	if a.WaitSeconds > 0 {
		p.WaitForOutput(ctx, min(time.Duration(a.WaitSeconds)*time.Second, processMaxWait))
	}
	running := p.Running()
	res := tools.OK(env, "process", report(env, p, running && a.WaitSeconds <= 0), 0, 0)
	res.Live = running
	return res, nil
}

func (t *ProcessTool) start(ctx context.Context, env *tools.Env, a processArgs) tools.Result {
	if err := t.manager.Check(a.Name); err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	dir, err := prepareCommand(ctx, env, a.Cwd, a.Argv, env.ApproveProcess)
	if err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	t.NoteChanges()
	if t.changes == nil {
		t.changes = watchFiles(env)
	}
	defer t.NoteChanges()
	p, err := t.manager.Start(ctx, process.Spec{
		Name: a.Name, Argv: a.Argv, Place: commandPlace(a.Cwd), FromWeb: fetchesWeb(a.Argv),
		Options: commandOptions(env, dir, nil),
	})
	if err != nil {
		return tools.Fail(env, "process", startError(a.Argv, err))
	}
	p.WaitForEnd(ctx, processMoment)
	text := report(env, p, false)
	if p.Failed() {
		return tools.Fail(env, "process", text)
	}
	return tools.OK(env, "process", text, 0, 0)
}

func (t *ProcessTool) stop(env *tools.Env, p *process.Process) tools.Result {
	if err := p.Stop(process.ByModel); err != nil {
		return tools.Fail(env, "process", err.Error())
	}
	return tools.OK(env, "process", report(env, p, false), 0, 0)
}

func (t *ProcessTool) list(env *tools.Env) tools.Result {
	list := t.manager.List()
	if len(list) == 0 {
		return tools.OK(env, "process", "no processes", 0, 0)
	}
	lines := make([]string, len(list))
	for i, p := range list {
		lines[i] = fmt.Sprintf("%q %s: %s", p.Name(), p.Status(), tools.FormatCommand(p.Argv()))
		if p.Place() != "." {
			lines[i] += " in " + tools.FormatCommand([]string{p.Place()})
		}
	}
	res := tools.OK(env, "process", strings.Join(lines, "\n"), 0, 0)
	res.Live = len(t.manager.Running()) > 0
	return res
}

func (t *ProcessTool) unknown(name string) string {
	known := "there are none; they end with the session"
	if list := t.manager.List(); len(list) > 0 {
		known = "there are: " + process.Names(list)
	}
	return fmt.Sprintf("no process is named %q; %s", name, known)
}

// report says what a process does and shows its output. mayWait adds that the model can
// wait for more when nothing is new.
func report(env *tools.Env, p *process.Process, mayWait bool) string {
	if p.FromWeb() && env.Session != nil {
		env.Session.Tainted = true
	}
	status := fmt.Sprintf("%q %s", p.Name(), p.Status())
	out := p.Read()
	text := security.RedactSecrets(plainOutput(string(out.Text)))
	hint := ""
	if mayWait {
		hint = "; set wait_seconds to wait for more"
	}
	switch {
	case text == "" && !out.New:
		return status + "\nno output yet" + hint
	case text == "":
		return status + "\nno new text" + hint
	case !out.New:
		status += "\nnothing new" + hint + ". The output so far:"
	}
	if over := len(text) - processModelBytes; over > 0 {
		text, out.Cut = strings.ToValidUTF8(text[over:], ""), true
	}
	if out.Cut {
		text = earlierOutput + text
	}
	return status + "\n" + text
}
