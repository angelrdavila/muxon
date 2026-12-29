package tui

import (
	"slices"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

// askCommand turns a request to run a command into a question with numbered choices.
func askCommand(req app.CommandAsked) askUserMsg {
	question := "Run this command?\n\n  " + tools.FormatCommand(req.Argv) + "\n"
	if req.Dir != "." {
		question += "  in " + tools.FormatCommand([]string{req.Dir}) + "\n"
	}
	if req.WebContent {
		question += "\nThe model has read content from the web, so check this command carefully.\n"
	}
	msg := askUserMsg{
		id:        req.ID,
		question:  question,
		choices:   []string{"Allow once", "Allow this command for the session", "Don't run it"},
		decisions: []tools.Decision{tools.AllowOnce, tools.AllowSession, tools.Deny},
	}
	if req.MayAllowAll {
		msg.choices = append(msg.choices, "Run all commands without asking")
		msg.decisions = append(msg.decisions, tools.AllowAll)
	}
	return msg
}

// commandAnswer reads a typed reply: a choice by its number or text, or yes. Any
// other text denies the command and goes to the model.
func (q askUserMsg) commandAnswer(line string) tools.CommandAnswer {
	line = strings.TrimSpace(line)
	if n, ok := chosen(line, len(q.choices)); ok {
		return tools.CommandAnswer{Decision: q.decisions[n]}
	}
	if n := slices.Index(q.choices, line); n >= 0 {
		return tools.CommandAnswer{Decision: q.decisions[n]}
	}
	if strings.EqualFold(line, "y") || strings.EqualFold(line, "yes") {
		return tools.CommandAnswer{Decision: tools.AllowOnce}
	}
	return tools.CommandAnswer{Comment: line}
}
