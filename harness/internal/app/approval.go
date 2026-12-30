package app

import "github.com/PLACEHOLDER/muxon/harness/internal/tools"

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
	question := "Run this command?"
	if r.KeepRunning {
		question = "Run this command and keep it running?"
	}
	a := Approval{
		ID: r.ID, Question: question, Detail: tools.FormatCommand(r.Argv), Place: commandPlace(r.Dir),
		Choices: choices("Allow this command for the session", "Don't run it", r.MayAllowAll),
	}
	if r.WebContent {
		a.Warnings = append(a.Warnings, "The model has read content from the web, so check this command carefully.")
	}
	return a
}

// commandPlace says where a command runs. See [tools.CommandRequest.Dir].
func commandPlace(dir string) string {
	if dir == "." {
		return "in the project folder"
	}
	return "in " + tools.FormatCommand([]string{dir})
}

// Describe puts the request in words.
func (r SiteAsked) Describe() Approval {
	a := Approval{
		ID: r.ID, Site: true, Question: "Open this site?", Detail: r.Address.String(), Place: "site: " + r.Address.Site(),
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
