package tui

import (
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestApprovalAnswers(t *testing.T) {
	t.Parallel()
	for _, mayAllowAll := range []bool{true, false} {
		command := app.CommandAsked{CommandRequest: tools.CommandRequest{Argv: []string{"zorp", "build"}, Dir: ".", MayAllowAll: mayAllowAll}}
		site := app.SiteAsked{SiteRequest: tools.SiteRequest{Address: webAddress(t, "http://localhost:3000"), MayAllowAll: mayAllowAll}}
		fourth := tools.Answer{Comment: "4"}
		if mayAllowAll {
			fourth = tools.Answer{Decision: tools.AllowAll}
		}
		for _, req := range []app.Approval{command.Describe(), site.Describe()} {
			for line, want := range map[string]tools.Answer{
				"1":                {Decision: tools.AllowOnce},
				"2":                {Decision: tools.AllowSession},
				"3":                {Decision: tools.Deny},
				"4":                fourth,
				"Allow once":       {Decision: tools.AllowOnce},
				"Yes":              {Decision: tools.AllowOnce},
				" y ":              {Decision: tools.AllowOnce},
				"":                 {},
				"use make instead": {Comment: "use make instead"},
			} {
				if got := askApproval(req).decision(line); got != want {
					t.Errorf("%s decision(%q) = %+v, want %+v", req.Question, line, got, want)
				}
			}
		}
	}
}

func webAddress(t *testing.T, raw string) security.Address {
	t.Helper()
	address, err := security.ParseAddress(raw)
	if err != nil {
		t.Fatal(err)
	}
	return address
}

func TestApprovalQuestionShowsWhatWouldHappen(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		req  app.Approval
		want []string
	}{
		{
			app.CommandAsked{CommandRequest: tools.CommandRequest{Argv: []string{"zorp", "a b"}, Dir: "web app", WebContent: true}}.Describe(),
			[]string{"Run this command?", `zorp "a b"`, `in "web app"`, "content from the web"},
		},
		{
			app.SiteAsked{SiteRequest: tools.SiteRequest{Address: webAddress(t, "https://p\u0430ypal.example/a"), WebContent: true}}.Describe(),
			[]string{"Open this site?", "https://xn--pypal-4ve.example/a", "site: https://xn--pypal-4ve.example\n", `p\u0430ypal.example`, "content from the web"},
		},
	} {
		msg := askApproval(tt.req)
		for _, want := range tt.want {
			if !strings.Contains(msg.question, want) {
				t.Errorf("question %q does not contain %q", msg.question, want)
			}
		}
		if len(msg.choices) != 3 {
			t.Errorf("choices = %q, want no offer to stop asking", msg.choices)
		}
	}
}
