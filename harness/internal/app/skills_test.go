package app

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// writeSkill writes a skill of the user. An empty body makes it a broken one.
func writeSkill(t *testing.T, home, name, body string) {
	t.Helper()
	path := filepath.Join(home, "skills", name, "SKILL.md")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("---\ndescription: How to "+name+"\n---\n"+body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func prompt(req provider.Request) string {
	var b strings.Builder
	for _, m := range req.Messages {
		b.WriteString(m.Content + "\n")
	}
	return b.String()
}

func TestSendWithLoadsSkills(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	writeSkill(t, home, "zorp", "Zorp with both hands.")
	s := testSession(t)
	events := watch(t, s)
	first := scripted.New([]provider.Response{{Text: "Hi."}})
	if err := send(t, s, "hello", first); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if strings.Contains(prompt(first.Requests()[0]), "both hands") {
		t.Error("Send loaded a skill")
	}

	second := scripted.New([]provider.Response{{Text: "Zorped."}})
	connect(t, s, second)
	if err := s.SendWith("zorp it", "zorp"); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[GoalFinished])
	if seen[0] != Event(GoalStarted{Text: "zorp it"}) {
		t.Errorf("first event = %#v", seen[0])
	}
	if got := prompt(second.Requests()[0]); !strings.Contains(got, "Zorp with both hands.") {
		t.Errorf("the first prompt lacks the skill:\n%s", got)
	}
}

func TestSendWithUnknownSkillStartsNothing(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	for _, name := range []string{"one", "two", "zorp"} {
		writeSkill(t, home, name, "Body.")
	}
	writeSkill(t, home, "broken", "")
	s := testSession(t)
	events := watch(t, s)
	connect(t, s, scripted.New(nil))
	for _, tt := range []struct {
		skills []string
		want   string
	}{
		{[]string{"zorp", "nope"}, `unknown skill "nope"; the skills are: `},
		{[]string{"broken"}, filepath.Join("broken", "SKILL.md")},
		{[]string{"one", "two", "zorp"}, `skill "zorp" not loaded: a goal can load 2, and has loaded one, two`},
	} {
		err := s.SendWith("zorp it", tt.skills...)
		if err == nil || !strings.Contains(err.Error(), tt.want) {
			t.Errorf("SendWith(%q) = %v, want %q", tt.skills, err, tt.want)
		}
	}
	if s.Running() || len(events) != 0 {
		t.Errorf("running = %t with %d events, want nothing started", s.Running(), len(events))
	}
}

func TestBrokenSkillIsToldOncePerSession(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	writeSkill(t, home, "broken", "")
	s := testSession(t)
	events := watch(t, s)
	var told []string
	goal := func() {
		t.Helper()
		if err := send(t, s, "hello", scripted.New([]provider.Response{{Text: "Hi."}})); err != nil {
			t.Fatal(err)
		}
		for _, ev := range until(t, events, isKind[GoalFinished]) {
			if ev, ok := ev.(EngineEvent); ok && ev.Type == "skill.skipped" {
				told = append(told, ev.Error)
			}
		}
	}
	goal()
	goal()
	if len(told) != 1 || !strings.Contains(told[0], "broken") {
		t.Errorf("told %q, want the broken skill once", told)
	}
	writeSkill(t, home, "worse", "")
	goal()
	if len(told) != 2 || !strings.Contains(told[1], "worse") {
		t.Errorf("told %q, want the new problem too", told)
	}
}

// TestUnfinishedGoalKeepsItsSkills covers each way to go on after a goal that stopped early.
func TestUnfinishedGoalKeepsItsSkills(t *testing.T) {
	for _, tt := range []struct {
		name string
		next func(*Session) error
		// resumed is whether the session was opened again before that, gone whether the user
		// deleted the skill, and want whether the goal has the skill.
		resumed, gone, want bool
	}{
		{name: "the button", next: (*Session).Continue, want: true},
		{name: "the button after a restart", next: (*Session).Continue, resumed: true, want: true},
		{name: "a typed answer", next: func(s *Session) error { return s.Send("go on please") }, want: true},
		{name: "a typed answer after a restart", next: func(s *Session) error { return s.SendPictures("go on please", nil) }, resumed: true, want: true},
		{name: "a skill that is gone", next: func(s *Session) error { return s.Send("go on please") }, gone: true},
		{name: "a skill that is gone, with the button", next: (*Session).Continue, gone: true},
	} {
		t.Run(tt.name, func(t *testing.T) { testUnfinishedGoal(t, tt.next, tt.resumed, tt.gone, tt.want) })
	}
}

func testUnfinishedGoal(t *testing.T, goOn func(*Session) error, resumed, gone, want bool) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	writeSkill(t, home, "zorp", "Zorp with both hands.")
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[session]\nmax_tool_rounds = 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := testSession(t)
	events := watch(t, s)
	load := toolCall(t, "skill", map[string]string{"name": "zorp"})
	if err := send(t, s, "zorp it", scripted.New([]provider.Response{load, load, {Text: "Not done."}, {Text: "Not done."}})); err != nil {
		t.Fatal(err)
	}
	if got := finished(t, events).Outcome; got.State != director.StatePaused || !slices.Equal(got.Skills, []string{"zorp"}) {
		t.Fatalf("outcome = %+v, want paused with the skill", got)
	}
	if gone {
		if err := os.RemoveAll(filepath.Join(home, "skills", "zorp")); err != nil {
			t.Fatal(err)
		}
	}
	if resumed {
		s = reopen(t, s)
		events = watch(t, s)
	}
	next := scripted.New([]provider.Response{{Text: "Zorped."}, {Text: "Hi."}})
	connect(t, s, next)
	if err := goOn(s); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if got := prompt(next.Requests()[0]); strings.Contains(got, "Zorp with both hands.") != want {
		t.Errorf("the goal goes on with its skill: %t, want %t:\n%s", !want, want, got)
	}
	if err := s.Send("something else"); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if got := prompt(next.Requests()[1]); strings.Contains(got, "Zorp with both hands.") {
		t.Errorf("a goal after one that is done still has the skill:\n%s", got)
	}
}
