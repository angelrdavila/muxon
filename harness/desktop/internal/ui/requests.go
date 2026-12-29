package ui

import (
	"cmp"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/state"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	webWarning  = "The model has read content from the web, so check this command carefully."
	autoWarning = "muxon runs every command as you, and asks again only after it read content from the web."
	unanswered  = "Not answered"
)

// commandChoice is an answer to a command that waits for the user.
type commandChoice struct {
	value, label string
	decision     tools.Decision
}

// commandChoices are the answers in the order of the card. FluidUI draws "decline" as
// a refusal.
var commandChoices = []commandChoice{
	{value: "decline", label: "Don't run it", decision: tools.Deny},
	{value: "once", label: "Allow once", decision: tools.AllowOnce},
	{value: "session", label: "Allow this command for the session", decision: tools.AllowSession},
	{value: "all", label: "Run all commands without asking", decision: tools.AllowAll},
}

// commandRow asks whether a command may run. Nothing in it takes the focus, so that
// a key meant for the prompt box cannot approve anything.
func (c *chatView) commandRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	request := row.Command
	command, place := tools.FormatCommand(request.Argv), "in the project folder"
	if request.Dir != "." {
		place = "in " + tools.FormatCommand([]string{request.Dir})
	}
	var options []fluidui.ApprovalOption
	for _, choice := range commandChoices {
		if choice.decision == tools.AllowAll && !request.MayAllowAll {
			continue
		}
		option := fluidui.ApprovalOption{Value: choice.value, Label: choice.label, Primary: choice.decision == tools.AllowOnce}
		if choice.decision == tools.AllowAll {
			option.Warning = autoWarning
		}
		options = append(options, option)
	}
	var card *fluidui.ApprovalRequest
	decide := func(answer tools.CommandAnswer, label string) {
		if err := c.session.Decide(request.ID, answer); err != nil {
			card.SetBusy(false)
			c.w.report("Answer", err)
			return
		}
		c.answered(request.ID, label)
	}
	open := fluidui.NewProperty(row.Open)
	parts := []fluidui.Element{
		fluidui.Text("Run this command?").FontSize(14).Weight(600),
		fluidui.NewApprovalRequest(fluidui.ApprovalRequestProps{
			Kind: fluidui.ApprovalCommand, Detail: command, Reason: place, Options: options,
			OnDecide: func(value string) {
				for _, choice := range commandChoices {
					if choice.value == value {
						decide(tools.CommandAnswer{Decision: choice.decision}, choice.label)
					}
				}
			},
		}).ID(row.ID + "-card").Into(&card),
		fluidui.NewPromptInput(fluidui.PromptInputProps{
			Placeholder: "Or say what muxon should do instead", SubmitLabel: "Refuse and send", MinRows: 1, MaxRows: 4,
			OnSubmit: func(text string) { decide(tools.CommandAnswer{Comment: text}, "Refused: "+text) },
		}).ID(row.ID + "-instead").BindVisible(open),
	}
	if request.WebContent {
		parts = append(parts, fluidui.Text(webWarning).FontSize(13).Tone(fluidui.ToneWarning).Fluid())
	}
	update := func(row *state.Row) {
		open.Set(row.Open)
		if !row.Open {
			card.SetDecision(decisionValue(row.Answer), cmp.Or(row.Answer, unanswered))
		}
	}
	if !row.Open {
		update(row)
	}
	c.announce(row, "Run this command? "+command+" "+place)
	return fluidui.FlexColumn(parts...).ID(row.ID).Gap(6), update
}

// answered shows the answer and moves the focus back to the prompt box.
func (c *chatView) answered(requestID, answer string) {
	c.chat.Answered(requestID, answer)
	c.sync()
	c.w.report("Focus", c.prompt.Focus())
}

// decisionValue is the value of the choice with that label. Other answers refuse.
func decisionValue(label string) string {
	for _, choice := range commandChoices {
		if choice.label == label {
			return choice.value
		}
	}
	return "decline"
}

// questionRow shows a question of the model, its choices and a field for another
// answer.
func (c *chatView) questionRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	question := row.Question
	reply := func(text string) {
		if err := c.session.Answer(question.ID, text); err != nil {
			c.w.report("Answer", err)
			return
		}
		c.answered(question.ID, text)
	}
	open := fluidui.NewProperty(row.Open)
	closed := fluidui.NewProperty(!row.Open)
	answer := fluidui.NewProperty(answerText(row))
	var choices []fluidui.Element
	for i, choice := range question.Choices {
		choices = append(choices, fluidui.FlexRow(
			fluidui.Button(fmt.Sprint(i+1)).ID(fmt.Sprintf("%s-choice-%d", row.ID, i)).AccessibleName("Answer: "+choice).
				Variant(fluidui.Outline).Small().NoShrink().OnClick(func() { reply(choice) }),
			fluidui.Text(choice).FontSize(14).Grow(1).Basis(fluidui.Px(0)),
		).Gap(10).Align(fluidui.AlignCenter))
	}
	choices = append(choices, fluidui.NewPromptInput(fluidui.PromptInputProps{
		Placeholder: "Type another answer", SubmitLabel: "Answer", MinRows: 1, MaxRows: 6, OnSubmit: reply,
	}).ID(row.ID+"-answer"))
	c.announce(row, "muxon asks: "+question.Text)
	return fluidui.FlexColumn(
			fluidui.Text(question.Text).FontSize(14).Weight(600).Fluid(),
			fluidui.FlexColumn(choices...).Gap(8).BindVisible(open),
			fluidui.Text("").BindText(answer).FontSize(14).Muted().Fluid().BindVisible(closed),
		).ID(row.ID).Gap(8), func(row *state.Row) {
			answer.Set(answerText(row))
			open.Set(row.Open)
			closed.Set(!row.Open)
		}
}

func answerText(row *state.Row) string {
	if row.Answer == "" {
		return unanswered
	}
	return "You answered: " + row.Answer
}

// announce lets a screen reader say that something waits for the user.
func (c *chatView) announce(row *state.Row, text string) {
	if row.Open {
		c.w.ui.AnnounceAccessibility(text, true)
	}
}

// autoSwitch turns auto mode on and off. It shows the state of the session, which a
// command card can also change.
func (c *chatView) autoSwitch() fluidui.Element {
	return fluidui.FlexRow(
		fluidui.Switch().ID("auto").AccessibleName("Run commands without asking").BindChecked(c.auto).OnChange(c.setAuto),
		fluidui.Text("Run commands without asking").FontSize(12).Muted(),
		fluidui.Text("On").ID("auto-on").FontSize(12).Weight(600).Tone(fluidui.ToneWarning).BindVisible(c.auto),
	).Gap(8).Align(fluidui.AlignCenter)
}

// setAuto follows the switch, which goes back when the session refuses. The switch
// writes its new state after this call, so going back waits for the next frame.
func (c *chatView) setAuto(on bool) {
	if on == c.session.Auto() {
		return
	}
	if err := c.session.SetAuto(on); err != nil {
		c.w.report("Change auto mode", err)
		c.w.ui.Post(func() { c.auto.Set(c.session.Auto()) })
	}
}
