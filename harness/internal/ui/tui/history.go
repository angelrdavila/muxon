package tui

import (
	"errors"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// resume shows the conversation that the session continues.
func (m *Model) resume() {
	past, stop := m.session.Subscribe(func(app.Event) {})
	stop()
	if len(m.session.History()) == 0 {
		m.appendLine("[harness] this session has no saved conversation, so it starts empty")
		return
	}
	for _, ev := range past.Events {
		switch ev := ev.(type) {
		case app.GoalStarted:
			m.transcript = append(m.transcript, entry{line: "> " + ev.Text})
		case app.GoalPictures:
			m.showTaken(ev)
		case app.AssistantText:
			m.transcript = append(m.transcript, entry{line: "[assistant] " + ev.Text})
		case app.ToolActivity:
			m.applyTool(ev.ToolActivity)
		case app.ContextRestored:
			m.usage.ShowContext(ev.Event)
		}
	}
	m.lastOutcome = m.session.LastOutcome()
	m.appendLine("[harness] resumed this session")
}

// undo reverts the newest batch of file changes and tells the model.
func (m *Model) undo() {
	res, err := m.session.Undo()
	if errors.Is(err, app.ErrBusy) {
		m.appendLine("a goal is running · /abort it before /undo")
		return
	}
	did, problem := app.DescribeUndo(res, err)
	for _, line := range did {
		m.appendLine(line)
	}
	if problem != "" {
		m.appendLine("[error] " + problem)
	}
}

// escalateCommand arms or cancels the stronger model for the next goal, or
// switches automatic escalation on or off for the session.
func (m *Model) escalateCommand(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		if m.session.Escalating() != "" {
			m.session.CancelEscalation()
			m.appendLine("[harness] the next goal uses " + m.conn().Model)
			return
		}
		m.escalate()
	case "on":
		m.session.SetAutoEscalation(true)
		m.appendLine("[harness] escalation on · a stuck goal may switch to the stronger model, within max_escalations")
	case "off":
		m.session.SetAutoEscalation(false)
		m.appendLine("[harness] escalation off · goals stay on the model you chose")
	default:
		m.appendLine("usage: /escalate [on|off]")
	}
}

// escalate makes the next goal use the stronger model, or says why it can't.
func (m *Model) escalate() {
	stronger, err := m.session.Escalate()
	if err != nil {
		m.appendLine("can't escalate: " + err.Error())
		return
	}
	m.appendLine("[harness] the next goal uses " + stronger + " · /escalate again to cancel")
}
