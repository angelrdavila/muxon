package app

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/testutil/testsession"
)

// writeNote runs a goal that writes notes.zz and returns its path.
func writeNote(t *testing.T, s *Session) string {
	t.Helper()
	events := watch(t, s)
	write := toolCall(t, "write", map[string]string{"path": "notes.zz", "content": "hello"})
	if err := send(t, s, "write a note", scripted.New([]provider.Response{write, {Text: "The note is there."}, {Text: "Nothing to check."}})); err != nil {
		t.Fatal(err)
	}
	for {
		if q, ok := (<-events).(QuestionAsked); ok {
			if err := s.Answer(q.ID, q.Choices[len(q.Choices)-1]); err != nil {
				t.Fatal(err)
			}
			break
		}
		if !s.Running() {
			break
		}
	}
	for s.Running() {
		<-events
	}
	path := filepath.Join(s.Workspace(), "notes.zz")
	if _, err := os.Stat(path); err != nil {
		t.Fatalf("the goal did not write the note: %v", err)
	}
	return path
}

func emptySession(t *testing.T, opt SessionOptions) *Session {
	t.Helper()
	opt.Version = "test"
	if opt.Workspace == "" {
		opt.Workspace = t.TempDir()
	}
	s := NewSession(opt)
	t.Cleanup(s.Close)
	return s
}

func TestUntrustedWorkspaceRunsNothing(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{})
	prov := scripted.New([]provider.Response{{Text: "Hi."}, {Text: "Hi."}})
	if err := send(t, s, "hello", prov); !errors.Is(err, ErrUntrusted) {
		t.Fatalf("Send() = %v, want ErrUntrusted", err)
	}
	if n := len(prov.Requests()); n != 0 || s.Running() {
		t.Errorf("the model got %d requests from an untrusted workspace", n)
	}
	s.TrustOnce()
	if security.IsTrustedRoot(s.Workspace()) {
		t.Error("trust for one session was saved")
	}
	events := watch(t, s)
	if err := send(t, s, "hello", prov); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if err := s.Trust(); err != nil || !security.IsTrustedRoot(s.Workspace()) {
		t.Errorf("Trust() = %v, saved %t", err, security.IsTrustedRoot(s.Workspace()))
	}
	if !emptySession(t, SessionOptions{Workspace: s.Workspace()}).Trusted() {
		t.Error("the next session asks for trust again")
	}
}

func TestSendNeedsAProvider(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{Trusted: true})
	if err := s.Send("hello"); !errors.Is(err, ErrNoProvider) {
		t.Errorf("Send() = %v, want ErrNoProvider", err)
	}
}

func TestUndoTellsTheModel(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{Trusted: true})
	path := writeNote(t, s)
	if next, err := s.NextUndo(); err != nil || !slices.Equal(next.Restored, []string{"notes.zz"}) {
		t.Errorf("NextUndo() = %+v, %v", next, err)
	}
	res, err := s.Undo()
	if err != nil || len(res.Restored) != 1 {
		t.Fatalf("Undo() = %+v, %v", res, err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("the note is still there: %v", err)
	}
	history := s.History()
	if last := history[len(history)-1]; last.Role != "user" || !strings.Contains(last.Content, "notes.zz") {
		t.Errorf("last message = %+v, want one about the undone file", last)
	}
	if _, err := s.Undo(); !errors.Is(err, checkpoint.ErrNone) {
		t.Errorf("second Undo() = %v, want ErrNone", err)
	}
}

func TestUndoKeepsLaterEdits(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{Trusted: true})
	path := writeNote(t, s)
	if err := os.WriteFile(path, []byte("my own edit"), 0o600); err != nil {
		t.Fatal(err)
	}
	var changed *checkpoint.ChangedError
	if _, err := s.Undo(); !errors.As(err, &changed) {
		t.Fatalf("Undo() = %v, want a ChangedError", err)
	}
	if got, err := os.ReadFile(path); err != nil || string(got) != "my own edit" {
		t.Errorf("the file is now %q, %v", got, err)
	}
}

func TestUndoAndClearWaitForTheGoal(t *testing.T) {
	t.Parallel()
	s := emptySession(t, SessionOptions{Trusted: true})
	stuck := blockingProvider{asked: make(chan struct{}, 1)}
	if err := send(t, s, "wait", stuck); err != nil {
		t.Fatal(err)
	}
	<-stuck.asked
	if _, err := s.NextUndo(); !errors.Is(err, ErrBusy) {
		t.Errorf("NextUndo() while running = %v, want ErrBusy", err)
	}
	if _, err := s.Undo(); !errors.Is(err, ErrBusy) {
		t.Errorf("Undo() while running = %v, want ErrBusy", err)
	}
	if err := s.Clear(); !errors.Is(err, ErrBusy) {
		t.Errorf("Clear() while running = %v, want ErrBusy", err)
	}
	if err := s.Continue(); !errors.Is(err, ErrNothingToContinue) {
		t.Errorf("Continue() while running = %v, want ErrNothingToContinue", err)
	}
}

func TestResumeShowsAndContinuesTheConversation(t *testing.T) {
	t.Parallel()
	first := emptySession(t, SessionOptions{Trusted: true})
	writeNote(t, first)
	id, past, err := LoadPast(first.Workspace(), "")
	if err != nil || id != first.ID() {
		t.Fatalf("LoadPast() = %q, %v, want %q", id, err, first.ID())
	}
	s := emptySession(t, SessionOptions{Workspace: first.Workspace(), ID: id, Past: &past, Trusted: true})
	snapshot, stop := s.Subscribe(func(Event) {})
	stop()
	var said, wrote bool
	for _, ev := range snapshot.Events {
		switch ev := ev.(type) {
		case AssistantText:
			said = said || ev.Text == "The note is there."
		case ToolActivity:
			wrote = wrote || ev.Name == "write" && ev.Done
		}
	}
	var usage Usage
	usage.ShowContext(past.Context)
	if usage.ContextTokens == 0 || usage.ContextWindow == 0 || usage.Model == "" {
		t.Errorf("the context of the last call is lost: %+v", usage)
	}
	if last := snapshot.Events[len(snapshot.Events)-1]; !reflect.DeepEqual(last, ContextRestored{past.Context}) {
		t.Errorf("the last event is %#v, want the context", last)
	}
	if snapshot.Events[0] != Event(GoalStarted{Text: "write a note"}) || !said || !wrote {
		t.Errorf("snapshot = %#v", snapshot.Events)
	}
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if _, past, err = LoadPast(s.Workspace(), id); err != nil || len(past.Messages) != 0 || past.Context.ContextTokens() != 0 || len(s.History()) != 0 {
		t.Errorf("after Clear: %d messages stored, %d in memory, %v", len(past.Messages), len(s.History()), err)
	}
}

func TestResumedCallsKeepTheirResults(t *testing.T) {
	t.Parallel()
	call := func(args string) director.PastMessage {
		return director.PastMessage{Message: provider.Message{Role: "assistant", ToolCalls: []provider.ToolCall{{ID: "same", Name: "read", Arguments: json.RawMessage(args)}}}}
	}
	result := func(text string) director.PastMessage {
		return director.PastMessage{Message: provider.Message{Role: "tool", ToolCallID: "same", Name: "read", Content: text}}
	}
	past := director.PastSession{Messages: []director.PastMessage{
		{Message: provider.Message{Role: "user", Content: "read them"}}, call(`{"path":"a"}`), result("A"), call(`{"path":"b"}`), result("B"), call(`{"path":"c"}`),
	}}
	snapshot, stop := emptySession(t, SessionOptions{Past: &past, Trusted: true}).Subscribe(func(Event) {})
	stop()
	var got []string
	for _, ev := range snapshot.Events {
		if act, ok := ev.(ToolActivity); ok {
			got = append(got, act.Output)
		}
	}
	if want := []string{"A", "B", ""}; !slices.Equal(got, want) {
		t.Errorf("the calls have the results %q, want %q", got, want)
	}
}

func TestSessionStoppedByACrashCanContinue(t *testing.T) {
	t.Parallel()
	past := director.PastSession{Messages: []director.PastMessage{{Message: provider.Message{Role: "user", Content: "add a page"}}}}
	s := emptySession(t, SessionOptions{Past: &past, Trusted: true})
	if got := s.LastOutcome(); got.State != director.StatePaused || !s.CanContinue() {
		t.Fatalf("outcome = %+v, can continue %t", got, s.CanContinue())
	}
	events := watch(t, s)
	prov := scripted.New([]provider.Response{{Text: "The page is done."}})
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	s.SetConnection(Connection{Provider: prov, Manifest: manifest})
	if err := s.Continue(); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	var sent strings.Builder
	for _, msg := range prov.Requests()[0].Messages {
		sent.WriteString(msg.Content)
	}
	if !strings.Contains(sent.String(), "add a page") || !strings.Contains(sent.String(), ContinueText) {
		t.Errorf("the model did not get the old conversation: %s", sent.String())
	}
	if s.CanContinue() {
		t.Error("a finished goal can still be continued")
	}
}

func TestPermission(t *testing.T) {
	t.Parallel()
	tests := []struct {
		permission, ceiling string
		start, auto         string
		err                 bool
	}{
		{"", "", PermissionEdit, PermissionFull, false},
		{PermissionFull, PermissionFull, PermissionFull, PermissionFull, false},
		{PermissionEdit, PermissionEdit, PermissionEdit, PermissionEdit, true},
		{PermissionFull, PermissionEdit, PermissionEdit, PermissionEdit, true},
		{"read-only", "read-only", "read-only", "read-only", true},
	}
	for _, tt := range tests {
		s := emptySession(t, SessionOptions{Permission: tt.permission, MaxPermission: tt.ceiling})
		if got := s.Permission(); got != tt.start {
			t.Errorf("%+v: starts with %q", tt, got)
		}
		if err := s.SetAuto(true); (err != nil) != tt.err || s.Permission() != tt.auto {
			t.Errorf("%+v: SetAuto() = %v, then %q", tt, err, s.Permission())
		}
	}
}

func TestEscalation(t *testing.T) {
	t.Parallel()
	manifest := &config.Manifest{
		Providers: map[string]config.ProviderDef{"zorp": {EscalatedModel: "big"}},
		Models:    []config.ModelDef{{ID: "small", Provider: "zorp", Model: "zorp/small"}, {ID: "big", Provider: "zorp", Model: "zorp/big"}},
		Roles:     map[string]config.RoleDef{"worker": {ModelID: "small"}},
	}
	conn := Connection{ProviderID: "zorp", Model: "zorp/small", Manifest: manifest}
	s := emptySession(t, SessionOptions{Connection: conn})
	stops := map[string]func(){
		"cancel":        s.CancelEscalation,
		"off":           func() { s.SetAutoEscalation(false) },
		"another model": func() { conn.Model = "zorp/other"; s.SetConnection(conn) },
	}
	for name, stop := range stops {
		if next, err := s.Escalate(); err != nil || next != "zorp/big" || s.Escalating() != next {
			t.Fatalf("Escalate() = %q, %v", next, err)
		}
		if stop(); s.Escalating() != "" {
			t.Errorf("%s: still escalating to %q", name, s.Escalating())
		}
	}
	manifest.Providers["zorp"] = config.ProviderDef{}
	if _, err := s.Escalate(); err == nil {
		t.Error("Escalate() without a stronger model = nil")
	}
}

func TestChangesCountFromTheFirstGoal(t *testing.T) {
	testsession.WithSnapshots(t)
	s := emptySession(t, SessionOptions{Trusted: true})
	if got, err := s.Changes(t.Context()); err != nil || len(got.Files) != 0 || got.Incomplete != "" {
		t.Errorf("Changes() before the first goal = %+v, %v", got, err)
	}
	writeNote(t, s)
	events := watch(t, s)
	if err := send(t, s, "thanks", scripted.New([]provider.Response{{Text: "You're welcome."}})); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	got, err := s.Changes(t.Context())
	if err != nil || len(got.Files) != 1 || got.Files[0].Path != "notes.zz" || got.Files[0].Kind != checkpoint.Added {
		t.Fatalf("Changes() = %+v, %v, want only the note", got, err)
	}
	if patch, err := s.Patch(t.Context(), got.Files[0]); !strings.Contains(patch, "\n+hello") || err != nil {
		t.Errorf("Patch() = %q, %v", patch, err)
	}
}

func TestContinueGetsAFreshTokenBudget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, "config.toml"), []byte("[session]\ntoken_budget = 500_000\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := testSession(t)
	events := watch(t, s)
	read := toolCall(t, "read", map[string]any{"path": "sum.go", "start_line": 1, "end_line": 5})
	read.Usage = provider.Usage{OutputTokens: 499_999}
	if err := send(t, s, "explain the sum", scripted.New([]provider.Response{read})); err != nil {
		t.Fatal(err)
	}
	got := finished(t, events).Outcome
	if got.State != director.StatePaused || got.Reason != "budget_exhausted" || !strings.Contains(got.Caveat(), "500000") {
		t.Fatalf("outcome = %+v, want paused at the limit of the config", got)
	}
	connect(t, s, scripted.New([]provider.Response{{Text: "It adds two numbers."}}))
	if err := s.Continue(); err != nil {
		t.Fatal(err)
	}
	if got := finished(t, events).Outcome; got.State != director.StateDone {
		t.Errorf("after Continue: %+v, want done", got)
	}
}
