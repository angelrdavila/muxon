package app

import (
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// AllowAllLabel is the answer that turns auto mode on.
const AllowAllLabel = "Run commands and open sites without asking"

// Approval is a request for the user's decision in plain words, without markup.
type Approval struct {
	// ID is what [Session.Decide] needs.
	ID string
	// Site is set when a site would open. Otherwise a command would run.
	Site     bool
	Question string
	// Detail is exactly what would run or open, and Place says where.
	Detail, Place string
	// Warnings are reasons to look twice.
	Warnings []string
	// Choices are the answers to offer. Any other text denies the request and goes to
	// the model as [tools.Answer.Comment].
	Choices []ApprovalChoice
}

// ApprovalChoice is one answer to an [Approval].
type ApprovalChoice struct {
	Label    string
	Decision tools.Decision
}

// Describe puts the request in words.
func (r CommandAsked) Describe() Approval {
	place := "in the project folder"
	switch {
	case r.Dir != ".":
		place = "in " + tools.FormatCommand([]string{r.Dir})
	case r.NoProject:
		place = "in the folder of this chat"
	}
	a := Approval{
		ID: r.ID, Question: "Run this command?", Detail: mask.Text(tools.FormatCommand(r.Argv)), Place: place,
		Choices: choices("Allow this command for the session", "Don't run it", r.MayAllowAll),
	}
	if len(r.Secrets) > 0 {
		a.forSecrets(r.Secrets)
	}
	if r.WebContent {
		a.Warnings = append(a.Warnings, "The model has read content from the web, so check this command carefully.")
	}
	return a
}

// forSecrets makes a the question whether a command may have secrets.
func (a *Approval) forSecrets(names []string) {
	what := "your secret " + names[0]
	if len(names) > 1 {
		what = "your secrets " + strings.Join(names, ", ")
	}
	a.Question = "Run this command with " + what + "?"
	a.Choices = choices("Allow this command with "+strings.Join(names, ", ")+" for the session", "Don't run it", false)
	a.Warnings = append(a.Warnings, "The command gets the real value and can send it anywhere. If it runs a script from its folder, the model may have written that.")
}

// Describe puts the request in words.
func (r SiteAsked) Describe() Approval {
	a := Approval{
		ID: r.ID, Site: true, Question: "Open this site?", Detail: mask.Text(r.Address.String()), Place: "site: " + r.Address.Site(),
		Choices: choices("Allow this site for the session", "Don't open it", r.MayAllowAll),
	}
	if name := r.Address.SpecialName(); name != "" {
		a.Warnings = append(a.Warnings, "The name of this site has special letters and may look like another one: "+name)
	}
	if r.WebContent {
		a.Warnings = append(a.Warnings, "The model has read content from the web, so check this address carefully.")
	}
	return a
}

func choices(session, deny string, mayAllowAll bool) []ApprovalChoice {
	list := []ApprovalChoice{
		{Label: "Allow once", Decision: tools.AllowOnce},
		{Label: session, Decision: tools.AllowSession},
		{Label: deny, Decision: tools.Deny},
	}
	if mayAllowAll {
		list = append(list, ApprovalChoice{Label: AllowAllLabel, Decision: tools.AllowAll})
	}
	return list
}
