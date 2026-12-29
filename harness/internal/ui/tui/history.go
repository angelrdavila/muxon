package tui

import (
	"errors"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
)

// resume continues a saved conversation and shows it.
func (m *Model) resume(past director.PastSession) {
	if len(past.Messages) == 0 {
		m.appendLine("[harness] this session has no saved conversation, so it starts empty")
		return
	}
	results := map[string]string{}
	for _, msg := range past.Messages {
		if msg.Role == "tool" {
			results[msg.ToolCallID] = msg.Content
		}
	}
	for _, msg := range past.Messages {
		m.history = append(m.history, msg.Message)
		text := strings.TrimSpace(msg.Content)
		switch {
		case msg.Role == "user" && !msg.FromHarness:
			m.transcript = append(m.transcript, entry{line: "> " + text})
		case msg.Role == "assistant" && text != "":
			m.transcript = append(m.transcript, entry{line: "[assistant] " + text})
		}
		for _, call := range msg.ToolCalls {
			if hiddenTools[call.Name] {
				continue
			}
			act := director.ToolActivity{Name: call.Name, Args: call.Arguments, Done: true, OK: true, Output: results[call.ID]}
			tc := newToolCall(act)
			tc.finish(act)
			m.transcript = append(m.transcript, entry{tool: tc})
		}
	}
	m.lastOutcome = director.Outcome{State: past.State}
	if past.State == "" {
		m.lastOutcome = director.Outcome{State: director.StatePaused, Reason: "interrupted"}
	}
	m.appendLine("[harness] resumed this session")
}

// undo reverts the newest batch of file changes and tells the model.
func (m *Model) undo() {
	if m.events != nil {
		m.appendLine("a goal is running · /abort it before /undo")
		return
	}
	res, err := director.Undo(m.opt.Workspace, m.opt.SessionID)
	if errors.Is(err, checkpoint.ErrNone) {
		m.appendLine("nothing to undo")
		return
	}
	if err != nil {
		m.appendLine("[error] undo failed: " + err.Error())
		return
	}
	if len(res.Restored) > 0 {
		m.appendLine("undid changes to " + strings.Join(res.Restored, ", "))
		m.history = append(append([]provider.Message(nil), m.history...), res.Note)
	}
	if res.Kept != "" {
		m.appendLine("the undone versions are in " + res.Kept)
	}
	if len(res.Unsaved) > 0 {
		m.appendLine("[error] not undone, because there is no earlier copy: " + strings.Join(res.Unsaved, ", "))
	}
}

// escalateCommand arms or cancels the stronger model for the next goal, or
// switches automatic escalation on or off for the session.
func (m *Model) escalateCommand(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		if m.escalateTo != "" {
			m.escalateTo = ""
			m.appendLine("[harness] the next goal uses " + m.opt.WorkerModel)
			return
		}
		m.escalate()
	case "on":
		m.escalationOff = false
		m.appendLine("[harness] escalation on · a stuck goal may switch to the stronger model, within max_escalations")
	case "off":
		m.escalateTo = ""
		m.escalationOff = true
		m.appendLine("[harness] escalation off · goals stay on the model you chose")
	default:
		m.appendLine("usage: /escalate [on|off]")
	}
}

// escalate makes the next goal use the stronger model, or says why it can't.
func (m *Model) escalate() {
	worker, err := router.ResolveWorker(m.opt.Manifest, "")
	if err != nil {
		m.appendLine("[error] can't escalate: " + err.Error())
		return
	}
	stronger, err := router.ResolveEscalated(m.opt.Manifest, worker)
	if err != nil {
		m.appendLine("can't escalate: " + err.Error())
		return
	}
	m.escalateTo = stronger.Model.Model
	m.appendLine("[harness] the next goal uses " + m.escalateTo + " · /escalate again to cancel")
}
