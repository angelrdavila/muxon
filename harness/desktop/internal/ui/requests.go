package ui

import (
	"cmp"
	"fmt"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

const (
	autoWarning = "muxon runs every command as you and opens any site, and asks again only after it read content from the web, and before a command or a website gets one of your secrets."
	unanswered  = "Not answered"
)

// decisionValues name the answers on a card. FluidUI draws "decline" as a refusal.
var decisionValues = map[tools.Decision]string{
	tools.Deny: "decline", tools.AllowOnce: "once", tools.AllowSession: "session", tools.AllowAll: "all",
}

// approvalRow asks whether a command may run or a site may open. Nothing in it takes
// the focus, so that a key meant for the prompt box cannot approve anything.
func (c *chatView) approvalRow(row *state.Row) (fluidui.Element, func(*state.Row)) {
	request := row.Approval
	var refuse, allow []fluidui.ApprovalOption
	for _, choice := range request.Choices {
		option := fluidui.ApprovalOption{Value: decisionValues[choice.Decision], Label: choice.Label, Primary: choice.Decision == tools.AllowOnce}
		if choice.Decision == tools.AllowAll {
			option.Warning = autoWarning
		}
		if choice.Decision == tools.Deny {
			refuse = append(refuse, option)
		} else {
			allow = append(allow, option)
		}
	}
	kind := fluidui.ApprovalCommand
	if request.Site {
		kind = fluidui.ApprovalPermission
	}
	var card *fluidui.ApprovalRequest
	decide := func(answer tools.Answer, label string) {
		if err := c.session.Decide(request.ID, answer); err != nil {
			card.SetBusy(false)
			c.w.report("Answer", err)
			return
		}
		c.answered(request.ID, label)
	}
	open := fluidui.NewProperty(row.Open)
	insteadID := row.ID + "-instead"
	parts := []fluidui.Element{
		fluidui.Text(request.Question).FontSize(14).Weight(600),
		fluidui.NewApprovalRequest(fluidui.ApprovalRequestProps{
			Kind: kind, Detail: request.Detail, Reason: request.Place, Options: append(refuse, allow...),
			OnDecide: func(value string) {
				for _, choice := range request.Choices {
					if decisionValues[choice.Decision] == value {
						decide(tools.Answer{Decision: choice.Decision}, choice.Label)
					}
				}
			},
		}).ID(row.ID + "-card").Into(&card),
		fluidui.NewPromptInput(fluidui.PromptInputProps{
			Placeholder: "Or say what muxon should do instead", SubmitLabel: "Refuse and send", MinRows: 1, MaxRows: 4,
			Value: c.written[insteadID], OnChange: c.rememberText(insteadID),
			OnSubmit: func(text string) { decide(tools.Answer{Comment: text}, "Refused: "+text) },
		}).ID(insteadID).BindVisible(open),
	}
	for _, warning := range request.Warnings {
		parts = append(parts, fluidui.Text(warning).FontSize(13).Tone(fluidui.ToneWarning).Fluid())
	}
	update := func(row *state.Row) {
		open.Set(row.Open)
		if !row.Open {
			card.SetDecision(decisionValue(request, row.Answer), cmp.Or(row.Answer, unanswered))
		}
	}
	if !row.Open {
		update(row)
	}
	c.announce(row, strings.Join(append([]string{request.Question, request.Detail, request.Place}, request.Warnings...), " "))
	return fluidui.FlexColumn(parts...).ID(row.ID).Gap(6), update
}

// answered shows the answer and moves the focus back to the prompt box.
func (c *chatView) answered(requestID, answer string) {
	c.chat.Answered(requestID, answer)
	c.sync()
	c.focus()
}

// decisionValue is the value of the choice with that label. Other answers refuse.
func decisionValue(request *app.Approval, label string) string {
	for _, choice := range request.Choices {
		if choice.Label == label {
			return decisionValues[choice.Decision]
		}
	}
	return decisionValues[tools.Deny]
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
	answerID := row.ID + "-answer"
	choices = append(choices, fluidui.NewPromptInput(fluidui.PromptInputProps{
		Placeholder: "Type another answer", SubmitLabel: "Answer", MinRows: 1, MaxRows: 6, OnSubmit: reply,
		Value: c.written[answerID], OnChange: c.rememberText(answerID),
	}).ID(answerID))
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
		fluidui.Switch().ID("auto").AccessibleName(app.AllowAllLabel).BindChecked(c.auto).OnChange(c.setAuto),
		fluidui.Text("Auto mode").FontSize(12).Muted().WithTooltip(autoWarning),
		fluidui.Text("").BindText(c.autoState).ID("auto-on").FontSize(12).Weight(600).Tone(fluidui.ToneWarning).BindVisible(c.auto),
	).Gap(8).Align(fluidui.AlignCenter)
}

// autoState is what the text next to the switch says while auto mode is on.
func autoState(session *app.Session) string {
	if session.AutoPaused() {
		return "Paused after web content"
	}
	return "On"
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
	c.autoState.Set(autoState(c.session))
}
