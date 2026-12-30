package ui

import (
	"bytes"
	"fmt"
	"slices"

	"github.com/PLACEHOLDER/muxon/harness/internal/process"
)

// processRun shows the output of a process that the agent started. The user can't type
// into it. It belongs to the UI thread.
type processRun struct {
	proc *process.Process
	// next is the position of the output that comes after waiting.
	next    int64
	waiting []byte
	plain   plainOutput
}

func (r *processRun) take(limit int) ([]byte, *shellEnd) {
	if len(r.waiting) == 0 {
		over := r.proc.Over()
		var output []byte
		output, r.next = r.proc.OutputFrom(r.next)
		if len(output) == 0 && over {
			info := r.proc.Info()
			return nil, &shellEnd{name: info.Name, code: info.Code}
		}
		r.waiting = r.plain.next(bytes.ReplaceAll(output, []byte("\n"), []byte("\r\n")))
	}
	n := min(limit, len(r.waiting))
	output := r.waiting[:n:n]
	r.waiting = r.waiting[n:]
	return output, nil
}

func (*processRun) send(string) error     { return nil }
func (*processRun) resize(int, int) error { return nil }

// close leaves the process alone, because it belongs to the session.
func (*processRun) close() error { return nil }

// syncProcesses makes the terminals of the open project match the processes of the
// session. A new one does not take the place of what the user looks at.
func (v *terminalTab) syncProcesses() {
	if v.open == nil {
		return
	}
	all := v.c.session.Processes()
	replaced := ""
	for p, t := range v.known {
		if slices.Contains(all, p) {
			continue
		}
		delete(v.known, p)
		if t != nil {
			if v.open.at == t {
				replaced = t.name()
			}
			v.drop(t)
		}
	}
	states := make([]process.State, len(all))
	for i, p := range all {
		info := p.Info()
		states[i] = info.State
		if _, known := v.known[p]; known {
			continue
		}
		if v.c.dismissed[p] {
			v.known[p] = nil
			continue
		}
		v.made++
		t := newTerminalView(v, v.open, fmt.Sprintf("process-%d", v.made), 0)
		t.proc = p
		if !v.put(t) {
			v.known[p] = nil
			continue
		}
		v.known[p] = t
		if v.open.at == nil || info.Name == replaced || p == v.c.watched {
			v.open.at = t
		}
		v.states = nil
	}
	if !slices.Equal(states, v.states) {
		v.states = states
		v.c.status.draw()
		v.draw()
	}
}

// forgetProcesses removes the terminals of the last session's processes.
func (v *terminalTab) forgetProcesses() {
	if v.unwatch != nil {
		v.unwatch()
		v.unwatch = nil
	}
	if v.open != nil && v.open.at != nil {
		v.c.watched = v.open.at.proc
	}
	for _, t := range v.known {
		if t != nil {
			v.drop(t)
		}
	}
	clear(v.known)
	v.states = nil
}

// showProcess goes to the newest process that runs.
func (w *Window) showProcess() {
	for _, tab := range w.panel.tabs {
		v, ok := tab.(*terminalTab)
		if !ok {
			continue
		}
		if w.panel.side == 0 {
			w.panel.toggle()
		}
		name, _ := v.label()
		w.report("Show the process", w.ui.SetTabsValue("panel-tabs", name))
		live := w.chat.session.LiveProcesses()
		if len(live) == 0 {
			return
		}
		if t := v.known[live[len(live)-1]]; t != nil {
			v.pick(t)
		}
	}
}
