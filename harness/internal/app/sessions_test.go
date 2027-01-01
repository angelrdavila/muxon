package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

// chatIn has a short conversation in a new session of workspace.
// chatIn returns a closed session in which the model answered goal.
func chatIn(t *testing.T, workspace, goal string) *Session {
	t.Helper()
	s := emptySession(t, SessionOptions{Workspace: workspace, Trusted: true})
	events := watch(t, s)
	if err := send(t, s, goal, scripted.New([]provider.Response{{Text: "Answer to " + goal}})); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	s.Close()
	return s
}

func sessionsOf(t *testing.T, f SessionFilter) SessionList {
	t.Helper()
	list, err := Sessions(t.Context(), f)
	if err != nil {
		t.Fatal(err)
	}
	return list
}

func titles(list SessionList) []string {
	var out []string
	for _, s := range list.Sessions {
		out = append(out, s.Title)
	}
	return out
}

func TestSessionsOfTwoProjects(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	first, second := t.TempDir(), t.TempDir()
	if list := sessionsOf(t, SessionFilter{Workspace: first}); len(list.Sessions) != 0 || list.More {
		t.Errorf("sessions before the first goal: %+v", list)
	}
	one := chatIn(t, first, "one")
	chatIn(t, second, "elsewhere")
	two := emptySession(t, SessionOptions{Workspace: first, Trusted: true})
	events := watch(t, two)
	if err := send(t, two, "\n  two\twords \x1b[1m \nand more", scripted.New([]provider.Response{{Text: "Hello."}})); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	emptySession(t, SessionOptions{Workspace: first})
	list := sessionsOf(t, SessionFilter{Workspace: first})
	if got := titles(list); !slices.Equal(got, []string{"two words [1m", "one"}) || list.More {
		t.Errorf("titles = %q, more %t", got, list.More)
	}
	if list.Sessions[0].ID != two.ID() || list.Sessions[1].ID != one.ID() || time.Since(list.Sessions[0].Active) > time.Minute {
		t.Errorf("sessions = %+v", list.Sessions)
	}
	if two.Title() != list.Sessions[0].Title {
		t.Errorf("the open session has the title %q, the list %q", two.Title(), list.Sessions[0].Title)
	}
	if got := titles(sessionsOf(t, SessionFilter{Workspace: second})); !slices.Equal(got, []string{"elsewhere"}) {
		t.Errorf("titles of the second project = %q", got)
	}

	if err := two.Clear(); err != nil {
		t.Fatal(err)
	}
	if got := titles(sessionsOf(t, SessionFilter{Workspace: first})); !slices.Equal(got, []string{"", "one"}) || two.Title() != "" {
		t.Errorf("titles after clearing = %q, of the open session %q", got, two.Title())
	}
}

func TestSessionsLimit(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	folder := t.TempDir()
	oldest := chatIn(t, folder, "1").ID()
	chatIn(t, folder, "2")
	chatIn(t, folder, "3")
	for _, tt := range []struct {
		limit   int
		include string
		want    string
		more    bool
	}{
		{0, "", "3 2 1", false}, {3, "", "3 2 1", false}, {2, "", "3 2", true}, {2, oldest, "3 1", true},
		{1, oldest, "1", true}, {3, oldest, "3 2 1", false}, {2, "not saved", "3 2", true},
	} {
		list := sessionsOf(t, SessionFilter{Workspace: folder, Limit: tt.limit, Include: []string{tt.include}})
		if got := strings.Join(titles(list), " "); got != tt.want || list.More != tt.more {
			t.Errorf("limit %d with %q = %q, more %t, want %q, %t", tt.limit, tt.include, got, list.More, tt.want, tt.more)
		}
	}
}

func TestSessionsIncludeSeveral(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	folder := t.TempDir()
	first, second := chatIn(t, folder, "1").ID(), chatIn(t, folder, "2").ID()
	chatIn(t, folder, "3")
	chatIn(t, folder, "4")
	for _, tt := range []struct {
		limit int
		want  string
	}{{1, "2 1"}, {2, "2 1"}, {3, "4 2 1"}, {4, "4 3 2 1"}} {
		list := sessionsOf(t, SessionFilter{Workspace: folder, Limit: tt.limit, Include: []string{first, second}})
		if got := strings.Join(titles(list), " "); got != tt.want || list.More != (tt.limit < 4) {
			t.Errorf("limit %d = %q, more %t, want %q", tt.limit, got, list.More, tt.want)
		}
	}
}

func TestArchive(t *testing.T) {
	setupProviders(t, "")
	folder, other := t.TempDir(), t.TempDir()
	ids := map[string]string{}
	for _, goal := range []string{"1", "2", "3", "4", "5"} {
		ids[goal] = chatIn(t, folder, goal).ID()
	}
	elsewhere := chatIn(t, other, "elsewhere").ID()
	set := func(do func(context.Context, string, string) error, goals ...string) {
		t.Helper()
		for _, goal := range goals {
			if err := do(t.Context(), folder, ids[goal]); err != nil {
				t.Fatal(err)
			}
		}
	}
	set(Archive, "2", "4")
	for _, tt := range []struct {
		archived bool
		limit    int
		include  string
		want     string
		more     bool
	}{
		{false, 0, "", "5 3 1", false}, {false, 3, "", "5 3 1", false}, {false, 2, "", "5 3", true},
		{false, 2, "1", "5 1", true}, {false, 3, "2", "5 3 1", false}, {false, 2, "2", "5 3", true},
		{true, 0, "", "4 2", false}, {true, 2, "", "4 2", false}, {true, 1, "", "4", true},
		{true, 1, "2", "2", true}, {true, 1, "5", "4", true}, {true, 2, "5", "4 2", false},
	} {
		list := sessionsOf(t, SessionFilter{Workspace: folder, Archived: tt.archived, Limit: tt.limit, Include: []string{ids[tt.include]}})
		if got := strings.Join(titles(list), " "); got != tt.want || list.More != tt.more || list.Archived != 2 {
			t.Errorf("archived %t, limit %d with %q = %q, more %t, %d archived, want %q, %t, 2",
				tt.archived, tt.limit, tt.include, got, list.More, list.Archived, tt.want, tt.more)
		}
	}
	if list := sessionsOf(t, SessionFilter{Workspace: other}); len(list.Sessions) != 1 || list.Archived != 0 {
		t.Errorf("the other project has %+v", list)
	}

	set(Restore, "4")
	if got := strings.Join(titles(sessionsOf(t, SessionFilter{Workspace: folder})), " "); got != "5 4 3 1" {
		t.Errorf("after restoring: %q", got)
	}

	past, _ := openSession(t, OpenOptions{Workspace: folder, ID: ids["2"]})
	if len(past.History()) != 2 {
		t.Errorf("the archived session has %d messages", len(past.History()))
	}
	if list := sessionsOf(t, SessionFilter{Workspace: folder}); list.Archived != 1 {
		t.Errorf("opening an archived session restored it: %+v", list)
	}
	past.TrustOnce()
	events := watch(t, past)
	if err := send(t, past, "go on", scripted.New([]provider.Response{{Text: "Sure."}})); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	list := sessionsOf(t, SessionFilter{Workspace: folder})
	if got := strings.Join(titles(list), " "); got != "2 5 4 3 1" || list.Archived != 0 {
		t.Errorf("after a goal in the archived session: %q, %d archived", got, list.Archived)
	}

	for name, err := range map[string]error{
		"never saved":          Archive(t.Context(), folder, "zorp"),
		"of another project":   Archive(t.Context(), folder, elsewhere),
		"restored, not saved":  Restore(t.Context(), folder, "zorp"),
		"in an unknown folder": Archive(t.Context(), filepath.Join(folder, "gone"), ids["1"]),
	} {
		if !errors.Is(err, db.ErrNoSession) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestTitle(t *testing.T) {
	t.Parallel()
	long := strings.Repeat("é", titleLength)
	for goal, want := range map[string]string{
		"": "", " \n\t\n": "", "Fix it": "Fix it", "\n\nFix  it\r\nnow": "Fix it", long: long, long + "é": strings.Repeat("é", titleLength-1) + "…",
	} {
		if got := title(goal); got != want {
			t.Errorf("title(%q) = %q, want %q", goal, got, want)
		}
	}
}

func TestOpenASavedSession(t *testing.T) {
	setupProviders(t, "")
	folder := t.TempDir()
	past := chatIn(t, folder, "remember this")
	chatIn(t, folder, "something else")
	for _, name := range []string{"with its folder", "after muxon gc"} {
		s, _ := openSession(t, OpenOptions{Workspace: folder, ID: past.ID()})
		if s.ID() != past.ID() || s.Title() != "remember this" || len(s.History()) != 2 || s.LastOutcome().State != director.StateDone {
			t.Errorf("%s: session %s, title %q, %d messages, outcome %+v", name, s.ID(), s.Title(), len(s.History()), s.LastOutcome())
		}
		s.Close()
		if _, err := session.GC(folder, time.Now().Add(30*24*time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(past.TracePath()); !os.IsNotExist(err) {
		t.Fatalf("muxon gc kept the session: %v", err)
	}
	if got := titles(sessionsOf(t, SessionFilter{Workspace: folder})); len(got) != 2 {
		t.Errorf("after muxon gc the list has %q", got)
	}

	s, _ := openSession(t, OpenOptions{Workspace: folder, ID: past.ID()})
	s.TrustOnce()
	events := watch(t, s)
	prov := scripted.New([]provider.Response{{Text: "I remember."}})
	if err := send(t, s, "what was it?", prov); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if sent := prov.Requests()[0].Messages; !slices.ContainsFunc(sent, func(m provider.Message) bool { return m.Content == "remember this" }) {
		t.Errorf("the model did not get the old conversation: %+v", sent)
	}
	if list := sessionsOf(t, SessionFilter{Workspace: folder}); list.Sessions[0].ID != past.ID() || len(list.Sessions) != 2 {
		t.Errorf("after continuing: %+v", list.Sessions)
	}
}

func TestOpenWhatIsNotSaved(t *testing.T) {
	setupProviders(t, "")
	folder := t.TempDir()
	if _, _, err := Open(OpenOptions{Workspace: folder, ID: "gone"}); err == nil || !strings.Contains(err.Error(), `"gone"`) {
		t.Errorf("Open() of an unknown session = %v", err)
	}
	newer := chatIn(t, folder, "from the future")
	if err := os.WriteFile(newer.TracePath(), []byte(`{"type":"session.start","schema_version":"9.0"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var schema *NewerSessionError
	if _, _, err := Open(OpenOptions{Workspace: folder, ID: newer.ID()}); !errors.As(err, &schema) {
		t.Errorf("Open() of a newer session = %v", err)
	}
	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, "muxon.sqlite"), []byte("not a database, but long enough to be read as one"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Sessions(t.Context(), SessionFilter{Workspace: folder}); err == nil {
		t.Error("Sessions() with a broken database = nil")
	}
	if err := Archive(t.Context(), folder, newer.ID()); err == nil {
		t.Error("Archive() with a broken database = nil")
	}
}
