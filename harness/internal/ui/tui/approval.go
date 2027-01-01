package tui

import (
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// askApproval turns a request for a decision into a question with numbered choices.
func askApproval(req app.Approval) askUserMsg {
	question := req.Question + "\n\n  " + req.Detail + "\n  " + req.Place + "\n"
	for _, warning := range req.Warnings {
		question += "\n" + warning + "\n"
	}
	msg := askUserMsg{id: req.ID, question: question}
	for _, choice := range req.Choices {
		msg.choices = append(msg.choices, choice.Label)
		msg.decisions = append(msg.decisions, choice.Decision)
	}
	return msg
}

// decision reads a typed reply: a choice by its number or text, or yes. Any other text
// denies the request and goes to the model.
func (q askUserMsg) decision(line string) tools.Answer {
	line = strings.TrimSpace(line)
	if n, ok := chosen(line, len(q.choices)); ok {
		return tools.Answer{Decision: q.decisions[n]}
	}
	if n := slices.Index(q.choices, line); n >= 0 {
		return tools.Answer{Decision: q.decisions[n]}
	}
	if strings.EqualFold(line, "y") || strings.EqualFold(line, "yes") {
		return tools.Answer{Decision: tools.AllowOnce}
	}
	return tools.Answer{Comment: line}
}
