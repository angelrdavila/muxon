package state

import (
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
)

// Status is what a session is doing and what it has used.
type Status struct {
	Running bool
	// State is the state of the engine, such as [director.StateVerifying].
	State string
	// Doing says what the model does in an unfinished reply, or is empty.
	Doing string

	Rounds, Checks int
	// LastCheck describes the last check of the work. It is empty before the first.
	LastCheck string
	CheckOK   bool

	InputTokens, CachedTokens, OutputTokens int
	CostUSD                                 float64
}

func (s *Status) start() {
	s.Running, s.State = true, director.StateActing
	s.LastCheck, s.CheckOK = "", false
}

func (s *Status) finish(out director.Outcome) {
	s.Running, s.State = false, out.State
}

func (s *Status) apply(ev observability.Event) {
	switch ev.Type {
	case "state.transition":
		if ev.To != "" {
			s.State = ev.To
		}
	case "tool.call":
		s.Rounds++
	case "verify.run":
		s.Checks++
		s.LastCheck, _ = describe(ev)
		s.CheckOK = ev.Passed
	case "model.response":
		s.InputTokens += ev.InputTokens
		s.OutputTokens += ev.OutputTokens
		s.CachedTokens += ev.CachedTokens
		s.CostUSD += ev.CostUSD
	}
}

// describe puts the events that a conversation shows in words. The others are "".
func describe(ev observability.Event) (text string, failed bool) {
	switch ev.Type {
	case "verify.run":
		result := "Checks passed"
		if !ev.Passed {
			result = fmt.Sprintf("Checks failed with exit code %d", ev.ExitCode)
		}
		took := time.Duration(ev.DurationMS) * time.Millisecond
		return fmt.Sprintf("%s · %s · %s", result, strings.Join(ev.Command, " "), took.Round(100*time.Millisecond)), !ev.Passed
	case "escalate":
		return fmt.Sprintf("Switched to the stronger model %s: %s", ev.ToModel, strings.ToLower(Words(ev.Reason))), false
	case "escalate.skipped":
		return "Stayed on the same model: " + ev.Reason, false
	case "test.record":
		if ev.OK {
			return "Test record saved", false
		}
		return "Test record not saved: " + ev.Error, true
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
