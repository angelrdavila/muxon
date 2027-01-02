package state

import (
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

func tool(id, name, args string, done, ok bool) app.Event {
	return app.ToolActivity{ToolActivity: director.ToolActivity{ID: id, Name: name, Args: json.RawMessage(args), Done: done, OK: ok}}
}

func piece(text, thinking string) app.Event {
	return app.AssistantDelta{Delta: provider.Delta{Text: text, Reasoning: thinking}}
}

func engine(ev observability.Event) app.Event { return app.EngineEvent{Event: ev} }

var (
	reset = app.AssistantDelta{Delta: provider.Delta{Reset: true}}
	done  = app.GoalFinished{Outcome: director.Outcome{State: director.StateDone, Reason: "verified"}}
	ask   = app.QuestionAsked{ID: "1", Text: "Really?"}
)

// transcript writes each row as "kind: text", with calls as their titles.
func transcript(c *Chat) string {
	var lines []string
	for _, row := range c.Rows() {
		text := row.Text
		for _, call := range row.Calls {
			text += fmt.Sprintf("[%s %t]", call.Title, call.Done)
		}
		if row.Question != nil {
			text = fmt.Sprintf("%s open=%t %s", row.Question.Text, row.Open, row.Answer)
		}
		if row.Live {
			text += "…"
		}
		if row.Thinking != "" {
			text += " (" + row.Thinking + ")"
		}
		lines = append(lines, strings.TrimSpace(string(row.Kind)+": "+text))
	}
	return strings.Join(lines, "\n")
}

func TestChat(t *testing.T) {
	tests := []struct {
		name   string
		events []app.Event
		want   string
	}{
		{"goal and answer", []app.Event{app.GoalStarted{Text: "hi"}, app.AssistantText{Text: "hello"}, done}, "goal: hi\nreply: hello\nend: Verified"},
		{"a reply grows", []app.Event{piece("", "hm"), piece("Hel", ""), piece("lo", "")}, "reply: Hello… (hm)"},
		{"the final text replaces the pieces", []app.Event{piece("Hel", "hm"), reset, app.AssistantText{Text: "Hello"}}, "reply: Hello"},
		{"pieces of a tool call disappear", []app.Event{piece(`{"tool`, ""), reset, tool("1", "write", `{"path":"a.zz"}`, false, false)}, "tools: [Write a.zz false]"},
		{"a new reply does not join a dropped one", []app.Event{piece("old", ""), reset, piece("new", "")}, "reply: new…"},
		{"reads in a row are one entry", []app.Event{
			tool("1", "read", `{"path":"a"}`, false, false), tool("1", "read", `{"path":"a"}`, true, true),
			tool("2", "read", `{"path":"b"}`, false, false), tool("3", "patch", `{"path":"b"}`, false, false),
			tool("2", "read", `{"path":"b"}`, true, true),
		}, "tools: [Read a true][Read b true]\ntools: [Edit b false]"},
		{"the pause of auto mode keeps an unfinished reply", []app.Event{piece("Hel", ""), app.AutoPaused{}, piece("lo", "")}, "note: " + app.AutoPaused{}.Describe() + "\nreply: Hello…"},
		{"questions and the end of a goal have their own rows", []app.Event{tool("1", "ask_user", `{}`, false, false), ask, app.RequestClosed{ID: "1"}}, "request: Really? open=false"},
		{"the end closes requests", []app.Event{ask, app.GoalFinished{Outcome: director.Outcome{State: director.StateFailed, Reason: "model_error"}, Error: "no network"}}, "request: Really? open=false\nend: Model error\nno network"},
		{"a tool that no list mentions", []app.Event{tool("1", "zorp-frobnicate", `{"x":"y"}`, true, true)}, "tools: [Zorp frobnicate y true]"},
		{"checks", []app.Event{
			engine(observability.Event{Type: "verify.run"}),
			app.CheckFinished{Result: verifier.Result{Command: []string{"zz", "check"}, ExitCode: 3, DurationMS: 1234}},
			app.CheckFinished{Result: verifier.Result{Command: []string{"zz"}, TimedOut: true}},
		}, "check: failed with exit code 3 · zz check · 1.2s\ncheck: did not finish in time · zz · 0s"},
		{"a check that runs", []app.Event{app.AssistantText{Text: "All done."}, app.CheckStarted{Command: []string{"zz", "check"}}}, "reply: All done.\ncheck: zz check…"},
		{"a command that waits for other sessions", []app.Event{
			app.CommandWaits{Command: []string{"zorp", "check"}}, app.CommandWaits{Command: []string{"zorp", "check"}, Started: true, Waited: 72 * time.Second},
		}, "note: " + app.CommandWaits{Command: []string{"zorp", "check"}}.Describe() + "\nnote: Started after waiting 1m12s: zorp check"},
		{"the result of a check replaces the running one", []app.Event{
			app.CheckStarted{Command: []string{"zz"}},
			engine(observability.Event{Type: "loop.detected"}),
			app.CheckFinished{Result: verifier.Result{Command: []string{"zz"}, Passed: true, DurationMS: 1234}},
			done,
		}, "check: passed · zz · 1.2s\nnote: The model was repeating itself, so muxon told it to try something else\nend: Verified"},
		{"a goal that is stopped during a check", []app.Event{
			app.CheckStarted{Command: []string{"zz"}}, app.GoalFinished{Outcome: director.Outcome{State: director.StateCancelled, Reason: "user_cancel"}},
		}, "check: did not finish · zz\nend: Stopped"},
		{"a cancelled goal", []app.Event{app.GoalFinished{Outcome: director.Outcome{State: director.StateCancelled, Reason: "user_cancel"}}}, "end: Stopped"},
		{"a skill that was left out", []app.Event{engine(observability.Event{Type: "skill.skipped", Error: "zorp/SKILL.md: no description"})}, "note: Skill left out: zorp/SKILL.md: no description"},
		{"a design file that was left out", []app.Event{engine(observability.Event{Type: "design.skipped", Error: "zorp is not a file"})}, "note: Design file left out: zorp is not a file"},
		{"a page has one line in a goal", []app.Event{
			app.GoalStarted{Text: "a"},
			app.PreviewOpened{Path: "a.html"},
			app.PreviewOpened{Path: "b.html"},
			app.PreviewOpened{Path: "a.html"},
			done,
			app.GoalStarted{Text: "b"},
			app.PreviewOpened{Path: "a.html"},
			app.PreviewOpened{Path: "a.html"},
		}, "goal: a\npage: a.html\npage: b.html\nend: Verified\ngoal: b\npage: a.html"},
		{"events that say nothing to the user", []app.Event{engine(observability.Event{Type: "zorp"}), app.RequestClosed{ID: "9"}}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			chat := NewChat(app.Snapshot{})
			for _, ev := range tt.events {
				chat.Apply(ev)
			}
			if got := transcript(chat); got != tt.want {
				t.Errorf("got:\n%s\nwant:\n%s", got, tt.want)
			}
		})
	}
}

func TestNoteKeepsAnUnfinishedReply(t *testing.T) {
	chat := NewChat(app.Snapshot{})
	chat.Apply(piece("Hel", "hm"))
	chat.Note("The next goal uses zz", false)
	chat.Apply(piece("lo", ""))
	if got, want := transcript(chat), "note: The next goal uses zz\nreply: Hello… (hm)"; got != want {
		t.Errorf("got:\n%s\nwant:\n%s", got, want)
	}
	chat.Apply(reset)
	chat.Apply(app.AssistantText{Text: "Hello"})
	if got, want := transcript(chat), "note: The next goal uses zz\nreply: Hello"; got != want {
		t.Errorf("after the final text:\n%s\nwant:\n%s", got, want)
	}
}

func TestChangesRaiseTheRevision(t *testing.T) {
	chat := NewChat(app.Snapshot{})
	chat.Apply(piece("a", ""))
	row := chat.Rows()[0]
	for _, ev := range []app.Event{piece("b", ""), reset, app.AssistantText{Text: "ab"}} {
		before := row.Rev
		chat.Apply(ev)
		if ev != app.Event(reset) && row.Rev <= before {
			t.Errorf("%#v did not raise the revision", ev)
		}
	}
	chat.Apply(ask)
	if open := chat.Open(); open == nil || open.Question.ID != "1" {
		t.Errorf("Open() = %+v", open)
	}
	request := chat.Rows()[1]
	before := request.Rev
	chat.Answered("1", "yes")
	if request.Rev <= before || request.Answer != "yes" {
		t.Errorf("after an answer: %+v", request)
	}
}

func TestStatus(t *testing.T) {
	chat := NewChat(app.Snapshot{})
	headline := func(want string, wantTone Tone) {
		t.Helper()
		if got, tone := chat.Status().Headline(); got != want || tone != wantTone {
			t.Errorf("Headline() = %q %d, want %q %d", got, tone, want, wantTone)
		}
	}
	headline("Ready", Plain)
	chat.Apply(app.GoalStarted{Text: "x"})
	headline("Working", Plain)
	chat.Apply(piece("", "hm"))
	headline("Thinking", Plain)
	chat.Apply(engine(observability.Event{Type: "model.call", InputTokens: 10, OutputTokens: 2, CostUSD: 0.5, CostKnown: true, ContextWindow: 100, ModelID: "zz"}))
	want := app.Usage{InputTokens: 10, OutputTokens: 2, CostUSD: 0.5, Model: "zz", ContextTokens: 12, ContextWindow: 100, ContextReply: 2}
	if got := chat.Status().Usage; got != want {
		t.Errorf("Usage = %+v, want %+v", got, want)
	}
	chat.Apply(engine(observability.Event{Type: "state.transition", To: director.StateVerifying}))
	headline("Checking the work", Plain)
	chat.Apply(ask)
	headline("Waiting for you", Warning)
	chat.Undone()
	headline("Waiting for you", Warning)
	chat.Apply(app.RequestClosed{ID: "1"})
	headline("Checking the work", Plain)
	chat.Apply(done)
	headline("Verified", Good)
	chat.Undone()
	headline("Ready", Plain)
	resumed := NewChat(app.Snapshot{Events: []app.Event{app.GoalStarted{Text: "x"}}})
	if got := resumed.Status(); got.Running || got.State != "" {
		t.Errorf("resumed: %+v", got)
	}
}

func TestOnlyPassedChecksLookGood(t *testing.T) {
	for _, tt := range []struct {
		state, reason, want string
		tone                Tone
	}{
		{director.StateDone, "verified", "Verified", Good},
		{director.StateDone, "unverified", "Not verified", Warning},
		{director.StateDone, director.ReasonPreexistingFailures, "Not verified", Warning},
		{director.StateDone, director.ReasonAffectedPassed, "Affected tests passed", Good},
		{director.StateDone, director.ReasonPickedPassed, "Picked tests passed", Warning},
		{director.StateDone, "answered", "Answered", Plain},
		{director.StateDone, "zorp_done", "Zorp done", Plain},
		{director.StateDone, "", "Done", Plain},
		{director.StateFailed, "verify_failed", "Verify failed", Bad},
		{director.StateFailed, "verified", "Verified", Bad},
		{director.StatePaused, "tool_rounds_exhausted", "Paused: tool rounds exhausted", Warning},
		{"zorp", "", "Zorp", Bad},
	} {
		if got, tone := ending(director.Outcome{State: tt.state, Reason: tt.reason}); got != tt.want || tone != tt.tone {
			t.Errorf("ending(%s, %s) = %q %d, want %q %d", tt.state, tt.reason, got, tone, tt.want, tt.tone)
		}
	}
	chat := NewChat(app.Snapshot{})
	chat.Apply(app.CheckFinished{Result: verifier.Result{Highlights: []string{"FAIL a"}, Excerpt: "end"}})
	chat.Apply(app.CheckFinished{Result: verifier.Result{Passed: true, Excerpt: "ok"}})
	chat.Apply(app.GoalFinished{Outcome: director.Outcome{State: director.StateDone, Reason: director.ReasonPreexistingFailures}})
	if end := chat.Rows()[2]; end.Text != "Not verified: "+director.PreexistingFailuresDetail {
		t.Errorf("end: %+v", end)
	}
	paused := NewChat(app.Snapshot{})
	paused.Apply(app.GoalFinished{Outcome: director.Outcome{State: director.StatePaused, Reason: "budget_exhausted", Limit: "token limit of 500 per goal (zorp_budget)"}})
	if end := paused.Rows()[0]; end.Text != "Paused: budget exhausted: token limit of 500 per goal (zorp_budget)" || end.Tone != Warning {
		t.Errorf("paused: %+v", end)
	}
	failed, passed := chat.Rows()[0], chat.Rows()[1]
	if failed.Tone != Bad || failed.Output != "FAIL a\n⋯\nend" || passed.Tone != Good || passed.Output != "ok" {
		t.Errorf("checks: %+v and %+v", failed, passed)
	}
}

func TestTasksFollowTheTodoTool(t *testing.T) {
	chat := NewChat(app.Snapshot{})
	todo := func(args string, ok bool) { chat.Apply(tool(args, "todo", args, true, ok)) }
	todo(`{"action":"add","text":"a"}`, true)
	todo(`{"action":"add","text":"b"}`, true)
	todo(`{"action":"add","text":"refused"}`, false)
	todo(`{"action":"done","id":1}`, true)
	todo(`{"action":"done", "id":1}`, true)
	todo(`{"action":"add","text":"c"}`, true)
	if want := []Task{{"a", true}, {"b", true}, {"c", false}}; !reflect.DeepEqual(chat.Tasks(), want) {
		t.Errorf("Tasks() = %v, want %v", chat.Tasks(), want)
	}
	chat.Apply(app.GoalStarted{})
	if len(chat.Tasks()) != 0 {
		t.Errorf("a new goal starts with %v", chat.Tasks())
	}
}

// Whatever the order, no event is lost, IDs stay unique and a screen that joins late
// shows the same.
func TestEventsInAnyOrder(t *testing.T) {
	all := []app.Event{
		app.GoalStarted{Text: "a"},
		app.GoalStarted{Text: "b"},
		piece("x", ""), piece("", "y"), reset, reset,
		app.AssistantText{Text: "z"},
		tool("1", "read", `{}`, false, false), tool("1", "read", `{}`, true, true), tool("2", "read", `[]`, true, false), tool("3", "todo", `7`, true, true),
		ask,
		app.CommandAsked{ID: "2"},
		app.SiteAsked{ID: "3"},
		app.RequestClosed{ID: "1"},
		app.RequestClosed{ID: "2"},
		app.RequestClosed{ID: "3"},
		app.CheckStarted{Command: []string{"zz"}},
		app.CheckFinished{},
		engine(observability.Event{Type: "loop.detected"}), done, done,
	}
	random := rand.New(rand.NewPCG(1, 2))
	for range 2000 {
		random.Shuffle(len(all), func(i, j int) { all[i], all[j] = all[j], all[i] })
		cut := random.IntN(len(all) + 1)
		whole := NewChat(app.Snapshot{})
		past := app.Snapshot{}
		for i, ev := range all {
			whole.Apply(ev)
			if i >= cut {
				continue
			}
			if d, ok := ev.(app.AssistantDelta); ok {
				past.Reply = app.Join(past.Reply, d.Delta)
			} else {
				past.Events = append(past.Events, ev)
			}
		}
		late := NewChat(past)
		for _, ev := range all[cut:] {
			late.Apply(ev)
		}
		ids := map[string]bool{}
		for _, row := range whole.Rows() {
			if ids[row.ID] {
				t.Fatalf("two rows are %s after %v", row.ID, all)
			}
			ids[row.ID] = true
		}
		whole.dropReply()
		late.dropReply()
		if a, b := transcript(whole), transcript(late); a != b {
			t.Fatalf("from the start:\n%s\n\njoined after %d events:\n%s\n\nevents %v", a, cut, b, all)
		}
	}
}
