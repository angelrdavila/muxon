package tui

import (
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

func TestCommandAnswers(t *testing.T) {
	all := app.CommandAsked{CommandRequest: tools.CommandRequest{Argv: []string{"zorp", "build"}, Dir: ".", MayAllowAll: true}}
	capped := all
	capped.MayAllowAll = false
	tests := []struct {
		name string
		req  app.CommandAsked
		line string
		want tools.CommandAnswer
	}{
		{"first choice", all, "1", tools.CommandAnswer{Decision: tools.AllowOnce}},
		{"second choice", all, "2", tools.CommandAnswer{Decision: tools.AllowSession}},
		{"third choice", all, "3", tools.CommandAnswer{Decision: tools.Deny}},
		{"fourth choice", all, "4", tools.CommandAnswer{Decision: tools.AllowAll}},
		{"fourth choice when it is not offered", capped, "4", tools.CommandAnswer{Comment: "4"}},
		{"choice by its text", all, "Allow once", tools.CommandAnswer{Decision: tools.AllowOnce}},
		{"yes", all, "Yes", tools.CommandAnswer{Decision: tools.AllowOnce}},
		{"y", all, " y ", tools.CommandAnswer{Decision: tools.AllowOnce}},
		{"nothing", all, "", tools.CommandAnswer{}},
		{"other text", all, "use make instead", tools.CommandAnswer{Comment: "use make instead"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := askCommand(tt.req).commandAnswer(tt.line); got != tt.want {
				t.Errorf("commandAnswer(%q) = %+v, want %+v", tt.line, got, tt.want)
			}
		})
	}
}

func TestCommandQuestionShowsWhatWouldRun(t *testing.T) {
	msg := askCommand(app.CommandAsked{CommandRequest: tools.CommandRequest{Argv: []string{"zorp", "a b"}, Dir: "web app", WebContent: true}})
	for _, want := range []string{`zorp "a b"`, `in "web app"`, "content from the web"} {
		if !strings.Contains(msg.question, want) {
			t.Errorf("question %q does not contain %q", msg.question, want)
		}
	}
	if len(msg.choices) != 3 {
		t.Errorf("choices = %q, want no offer to run everything", msg.choices)
	}
}
