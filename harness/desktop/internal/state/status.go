package state

import (
	"cmp"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

// Tone says how good a message is.
type Tone int

// The tones.
const (
	Plain Tone = iota
	Good
	Warning
	Bad
)

// Status is what a session is doing and what it has used.
type Status struct {
	Running bool
	// Waiting is set while the goal waits for an answer of the user.
	Waiting bool
	// State is the state of the engine, such as [director.StateVerifying].
	State string
	// Reason says why the last goal ended as it did.
	Reason string
	// Doing says what the model does in an unfinished reply, or is empty.
	Doing string
	// Model does the work of the last goal, and ProviderID is where that goal started.
	// They are empty when the goal does not tell.
	ProviderID, Model string

	Usage app.Usage
}

// Headline says in a few words what the session does, or how its last goal ended.
func (s Status) Headline() (string, Tone) {
	switch {
	case s.Waiting:
		return "Waiting for you", Warning
	case s.Running && s.State == director.StateVerifying:
		return "Checking the work", Plain
	case s.Running && s.Doing != "":
		return Words(s.Doing), Plain
	case s.Running:
		return "Working", Plain
	case s.State == "":
		return "Ready", Plain
	default:
		return ending(director.Outcome{State: s.State, Reason: s.Reason})
	}
}

// ending says how a goal ended. Only work that passed its checks is [Good].
func ending(out director.Outcome) (string, Tone) {
	switch {
	case out.State == director.StateCancelled:
		return "Stopped", Plain
	case out.State == director.StatePaused:
		return "Paused: " + strings.ToLower(Words(out.Reason)), Warning
	case out.State != director.StateDone:
		return Words(cmp.Or(out.Reason, out.State)), Bad
	case out.Reason == "verified":
		return "Verified", Good
	case out.Reason == director.ReasonAffectedPassed:
		return Words(out.Reason), Good
	case out.Reason == director.ReasonPickedPassed:
		return Words(out.Reason), Warning
	case out.Reason == "unverified", out.Reason == director.ReasonPreexistingFailures:
		return "Not verified", Warning
	default:
		return Words(cmp.Or(out.Reason, out.State)), Plain
	}
}

func (s *Status) start(ev app.GoalStarted) {
	s.Running, s.State, s.Reason = true, director.StateActing, ""
	s.ProviderID, s.Model = ev.ProviderID, ev.Model
}

func (s *Status) finish(out director.Outcome) {
	s.Running, s.State, s.Reason = false, out.State, out.Reason
}

func (s *Status) apply(ev observability.Event) {
	s.Usage.Add(ev)
	if ev.Type == "state.transition" && ev.To != "" {
		s.State = ev.To
	}
	if ev.Type == "escalate" && ev.ToModel != "" {
		s.Model = ev.ToModel
	}
}

// describeCheck puts a check in words, after how it went.
func describeCheck(res verifier.Result) string {
	result := "passed"
	switch {
	case res.TimedOut:
		result = "did not finish in time"
	case !res.Passed:
		result = fmt.Sprintf("failed with exit code %d", res.ExitCode)
	}
	took := time.Duration(res.DurationMS) * time.Millisecond
	return fmt.Sprintf("%s · %s · %s", result, tools.FormatCommand(res.Command), took.Round(100*time.Millisecond))
}

// checkOutput is what a check printed, as far as the engine kept it.
func checkOutput(res verifier.Result) string {
	if len(res.Highlights) == 0 {
		return res.Excerpt
	}
	return strings.Join(res.Highlights, "\n") + "\n⋯\n" + res.Excerpt
}

// describe puts the events that a conversation shows in words. The others are "".
func describe(ev observability.Event) (text string, failed bool) {
	switch ev.Type {
	case "escalate":
		return fmt.Sprintf("Switched to the stronger model %s: %s", ev.ToModel, strings.ToLower(Words(ev.Reason))), false
	case "escalate.skipped":
		return "Stayed on the same model: " + ev.Reason, false
	case "vision.off":
		return app.PicturesUnseen, true
	case "vision.refused":
		return app.PicturesRefused, true
	case "test.record":
		if ev.OK {
			return "Test record saved", false
		}
		return "Test record not saved: " + ev.Error, true
	case "skill.skipped":
		return "Skill left out: " + ev.Error, true
	case "design.skipped":
		return "Design file left out: " + ev.Error, true
	case "secrets.skipped":
		return app.SecretsUnread + ev.Error, true
	case "loop.detected":
		return "The model was repeating itself, so muxon told it to try something else", false
	default:
		return "", false
	}
}

// follow applies a successful call of the todo tool to the plan.
func follow(tasks []Task, act director.ToolActivity) []Task {
	if act.Name != "todo" {
		return tasks
	}
	var args struct {
		Action string `json:"action"`
		Text   string `json:"text"`
		ID     int    `json:"id"`
	}
	if json.Unmarshal(act.Args, &args) != nil {
		return tasks
	}
	next := append([]Task(nil), tasks...)
	switch args.Action {
	case "add":
		return append(next, Task{Text: args.Text})
	case "done":
		open := 0
		for i := range next {
			if next[i].Done {
				continue
			}
			if open++; open == args.ID {
				next[i].Done = true
				break
			}
		}
	}
	return next
}
