package app

import (
	"testing"

	"github.com/google/go-cmp/cmp"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestDescribeApprovals(t *testing.T) {
	t.Parallel()
	site := func(raw string, req tools.SiteRequest) SiteAsked {
		address, err := security.ParseAddress(raw)
		if err != nil {
			t.Fatal(err)
		}
		req.Address = address
		return SiteAsked{ID: "1", SiteRequest: req}
	}
	command := []ApprovalChoice{
		{"Allow once", tools.AllowOnce}, {"Allow this command for the session", tools.AllowSession}, {"Don't run it", tools.Deny},
	}
	open := []ApprovalChoice{
		{"Allow once", tools.AllowOnce}, {"Allow this site for the session", tools.AllowSession}, {"Don't open it", tools.Deny},
	}
	all := ApprovalChoice{AllowAllLabel, tools.AllowAll}
	for name, tt := range map[string]struct {
		request interface{ Describe() Approval }
		want    Approval
	}{
		"command": {
			CommandAsked{ID: "1", CommandRequest: tools.CommandRequest{Argv: []string{"zorp", "a\n"}, Dir: ".", MayAllowAll: true}},
			Approval{ID: "1", Question: "Run this command?", Detail: `zorp "a\n"`, Place: "in the project folder", Choices: append(command[:3:3], all)},
		},
		"command in a chat without a project": {
			CommandAsked{ID: "1", CommandRequest: tools.CommandRequest{Argv: []string{"zorp"}, Dir: "."}, NoProject: true},
			Approval{ID: "1", Question: "Run this command?", Detail: "zorp", Place: "in the folder of this chat", Choices: command},
		},
		"command after web content": {
			CommandAsked{ID: "1", CommandRequest: tools.CommandRequest{Argv: []string{"zorp"}, Dir: "a b", WebContent: true}},
			Approval{
				ID: "1", Question: "Run this command?", Detail: "zorp", Place: `in "a b"`, Choices: command,
				Warnings: []string{"The model has read content from the web, so check this command carefully."},
			},
		},
		"command with secrets": {
			CommandAsked{ID: "1", CommandRequest: tools.CommandRequest{Argv: []string{"zorp"}, Dir: ".", Secrets: []string{"A", "B"}}},
			Approval{
				ID: "1", Question: "Run this command with your secrets A, B?", Detail: "zorp", Place: "in the project folder",
				Choices: []ApprovalChoice{
					{"Allow once", tools.AllowOnce}, {"Allow this command with A, B for the session", tools.AllowSession}, {"Don't run it", tools.Deny},
				},
				Warnings: []string{"The command gets the real value and can send it anywhere. If it runs a script from its folder, the model may have written that."},
			},
		},
		"site": {
			site("http://localhost:3000/a?b=\"c", tools.SiteRequest{MayAllowAll: true}),
			Approval{ID: "1", Site: true, Question: "Open this site?", Detail: "http://localhost:3000/a?b=%22c", Place: "site: http://localhost:3000", Choices: append(open[:3:3], all)},
		},
		"secret on a site": {
			site("https://shop.test/login?a=b", tools.SiteRequest{Secret: "LOGIN", Field: `textbox "Word"`}),
			Approval{
				ID: "1", Site: true, Question: "Type your secret LOGIN into this website?", Detail: `textbox "Word"`, Place: "site: https://shop.test",
				Choices: []ApprovalChoice{
					{"Allow once", tools.AllowOnce}, {"Allow LOGIN on this site for the session", tools.AllowSession}, {"Don't type it", tools.Deny},
				},
				Warnings: []string{"The website gets the real value. Check that this is the field for it."},
			},
		},
		"secret on a site in another page, after web content": {
			site("https://shop.test", tools.SiteRequest{Secret: "LOGIN", Field: `textbox "Word"`, Page: "https://ads.test", WebContent: true}),
			Approval{
				ID: "1", Site: true, Question: "Type your secret LOGIN into this website?", Detail: `textbox "Word"`, Place: "site: https://shop.test",
				Choices: []ApprovalChoice{{"Allow once", tools.AllowOnce}, {"Don't type it", tools.Deny}},
				Warnings: []string{
					"The website gets the real value. Check that this is the field for it.",
					"The field belongs to this site, but is shown inside a page of https://ads.test.",
					"The model has read content from the web, which can have told it to do this.",
				},
			},
		},
		"site that looks like another one, after web content": {
			site("https://p\u0430ypal.example/login", tools.SiteRequest{WebContent: true}),
			Approval{
				ID: "1", Site: true, Question: "Open this site?", Detail: "https://xn--pypal-4ve.example/login", Place: "site: https://xn--pypal-4ve.example", Choices: open,
				Warnings: []string{
					`The name of this site has special letters and may look like another one: p\u0430ypal.example`,
					"The model has read content from the web, so check this address carefully.",
				},
			},
		},
	} {
		t.Run(name, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, tt.request.Describe()); diff != "" {
				t.Errorf("Describe() (-want +got):\n%s", diff)
			}
		})
	}
}
