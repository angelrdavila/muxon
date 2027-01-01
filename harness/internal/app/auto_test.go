package app

import (
	"slices"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func command(t *testing.T, argv ...string) provider.Response {
	t.Helper()
	return toolCall(t, "shell", map[string]any{"argv": argv})
}

func nextCommand(t *testing.T, events <-chan Event) CommandAsked {
	t.Helper()
	seen := until(t, events, isKind[CommandAsked])
	return seen[len(seen)-1].(CommandAsked)
}

func setAuto(t *testing.T, s *Session, on bool) {
	t.Helper()
	if err := s.SetAuto(on); err != nil {
		t.Fatal(err)
	}
}

func TestAutoModeApprovesTheOpenRequest(t *testing.T) {
	t.Parallel()
	for _, call := range []struct {
		name string
		tool string
		args map[string]any
	}{
		{"command", "shell", map[string]any{"argv": []string{"go", "version"}}},
		{"site", "fetch", map[string]any{"url": "http://127.0.0.1:1/zorp"}},
	} {
		t.Run(call.name, func(t *testing.T) {
			s := testSession(t)
			events := watch(t, s)
			script := []provider.Response{toolCall(t, call.tool, call.args), command(t, "go", "env", "GOOS"), {Text: "Done."}}
			if err := send(t, s, "look", scripted.New(script)); err != nil {
				t.Fatal(err)
			}
			until(t, events, func(ev Event) bool { return isKind[CommandAsked](ev) || isKind[SiteAsked](ev) })
			setAuto(t, s, true)
			seen := until(t, events, isKind[GoalFinished])
			if !slices.Contains(seen, Event(RequestClosed{ID: "1", Answer: AllowAllLabel})) {
				t.Errorf("the open request was not approved: %#v", seen)
			}
			if slices.ContainsFunc(seen, isKind[CommandAsked]) || slices.ContainsFunc(seen, isKind[AutoPaused]) {
				t.Errorf("auto mode asked or paused without web content: %#v", seen)
			}
		})
	}
}

func TestAutoModeLeavesAQuestionToTheUser(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	events := watch(t, s)
	question := toolCall(t, "ask_user", map[string]any{"question": "Which one?"})
	if err := send(t, s, "choose", scripted.New([]provider.Response{question, {Text: "Done."}})); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[QuestionAsked])
	setAuto(t, s, true)
	if err := s.Answer(seen[len(seen)-1].(QuestionAsked).ID, "this one"); err != nil {
		t.Errorf("Answer() after auto mode was turned on = %v", err)
	}
	until(t, events, isKind[GoalFinished])
}

func TestAutoModePausesAfterWebContent(t *testing.T) {
	t.Parallel()
	const address = "https://docs.example/x"
	for _, early := range []bool{true, false} {
		name := "turned on after web content"
		if early {
			name = "on before web content"
		}
		t.Run(name, func(t *testing.T) {
			s := testSession(t)
			events := watch(t, s)
			setAuto(t, s, early)
			script := []provider.Response{command(t, "go", "help", address), command(t, "go", "version"), {Text: "Done."}}
			if err := send(t, s, "look", scripted.New(script)); err != nil {
				t.Fatal(err)
			}
			if !early {
				if err := s.Decide(nextCommand(t, events).ID, tools.Answer{Decision: tools.AllowOnce}); err != nil {
					t.Fatal(err)
				}
			}
			seen := until(t, events, isKind[CommandAsked])
			req := seen[len(seen)-1].(CommandAsked)
			if !req.WebContent {
				t.Errorf("request = %+v, want one after web content", req)
			}
			if got := slices.ContainsFunc(seen, isKind[AutoPaused]); got != early || s.AutoPaused() != early {
				t.Errorf("before the switch: event %t, AutoPaused() = %t, want %t", got, s.AutoPaused(), early)
			}
			if !early {
				setAuto(t, s, true)
				until(t, events, isKind[AutoPaused])
				if !s.AutoPaused() {
					t.Error("AutoPaused() = false after auto mode was turned on")
				}
			}
			setAuto(t, s, true)
			if err := s.Decide(req.ID, tools.Answer{Decision: tools.AllowOnce}); err != nil {
				t.Errorf("auto mode answered a request after web content: %v", err)
			}
			if rest := until(t, events, isKind[GoalFinished]); slices.ContainsFunc(rest, isKind[AutoPaused]) {
				t.Error("the pause was reported twice")
			}
			if s.AutoPaused() || !s.Auto() {
				t.Errorf("after the goal: AutoPaused() = %t, Auto() = %t", s.AutoPaused(), s.Auto())
			}

			if err := send(t, s, "again", scripted.New([]provider.Response{command(t, "go", "version"), {Text: "Done."}})); err != nil {
				t.Fatal(err)
			}
			if next := until(t, events, isKind[GoalFinished]); slices.ContainsFunc(next, isKind[CommandAsked]) {
				t.Error("the next goal still asks")
			}
		})
	}
}

func TestAutoModeTurnedOnWhileARequestOpens(t *testing.T) {
	t.Parallel()
	s := testSession(t)
	setAuto(t, s, true)
	answer, err := s.askCommand(t.Context(), tools.CommandRequest{Argv: []string{"zorp"}, Dir: ".", MayAllowAll: true})
	if err != nil || answer.Decision != tools.AllowOnce {
		t.Errorf("askCommand() = %+v, %v, want it allowed", answer, err)
	}
}
