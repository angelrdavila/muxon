package app

import (
	"context"
	"database/sql"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
)

// noted is a session that wrote notes.zz.
func noted(t *testing.T, workspace, id string) *Session {
	t.Helper()
	s := emptySession(t, SessionOptions{Workspace: workspace, ID: id, Trusted: true})
	writeNote(t, s)
	return s
}

func folderOf(s *Session) string { return filepath.Dir(s.TracePath()) }

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Lstat(path)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		t.Fatal(err)
	}
	return err == nil
}

// execute changes the database behind the back of muxon.
func execute(t *testing.T, statement string) {
	t.Helper()
	path, err := db.File()
	if err != nil {
		t.Fatal(err)
	}
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := raw.Exec(statement); err != nil {
		t.Fatal(err)
	}
	if err := raw.Close(); err != nil {
		t.Fatal(err)
	}
}

func TestDelete(t *testing.T) {
	setupProviders(t, "")
	first, second := t.TempDir(), t.TempDir()
	gone, twin := noted(t, first, "same"), noted(t, second, "same")
	gone.Close()
	kept := chatIn(t, first, "kept")
	if err := Archive(t.Context(), first, "same"); err != nil {
		t.Fatal(err)
	}
	if err := Delete(t.Context(), first, "same"); err != nil {
		t.Fatal(err)
	}
	if list := sessionsOf(t, SessionFilter{Workspace: first}); !slices.Equal(titles(list), []string{"kept"}) || list.Archived != 0 {
		t.Errorf("the project has %+v", list)
	}
	if exists(t, folderOf(gone)) || !exists(t, filepath.Join(first, "notes.zz")) || !exists(t, folderOf(kept)) {
		t.Errorf("folder of the session %t, note %t, folder of the other session %t",
			exists(t, folderOf(gone)), exists(t, filepath.Join(first, "notes.zz")), exists(t, folderOf(kept)))
	}
	if _, _, err := Open(OpenOptions{Workspace: first, ID: "same"}); err == nil || !strings.Contains(err.Error(), `no session "same"`) {
		t.Errorf("Open() of the deleted session = %v", err)
	}
	if err := Delete(t.Context(), first, "same"); !errors.Is(err, db.ErrNoSession) {
		t.Errorf("the second Delete() = %v", err)
	}

	if got := titles(sessionsOf(t, SessionFilter{Workspace: second})); !slices.Equal(got, []string{"write a note"}) {
		t.Errorf("the other project has %q", got)
	}
	if undone, err := twin.Undo(); err != nil || !slices.Equal(undone.Restored, []string{"notes.zz"}) {
		t.Errorf("Undo() of the session with the same id = %+v, %v", undone, err)
	}
}

func TestDeleteRefuses(t *testing.T) {
	setupProviders(t, "")
	workspace := filepath.Join(t.TempDir(), "project")
	for _, dir := range []string{"sessions/unlisted", "sessions/keep", "shadow"} {
		if err := os.MkdirAll(filepath.Join(workspace, ".muxon", filepath.FromSlash(dir)), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	database, err := db.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	ids := []string{"", ".", "..", "../sessions/keep", `..\keep`, "/"}
	for _, id := range ids {
		if _, err := database.StartChat(db.Chat{SessionID: id, Workspace: workspace}); err != nil {
			t.Fatal(err)
		}
		if err := Delete(t.Context(), workspace, id); err == nil || errors.As(err, new(*LeftError)) {
			t.Errorf("Delete(%q) = %v", id, err)
		}
	}
	if err := Delete(t.Context(), workspace, "unlisted"); !errors.Is(err, db.ErrNoSession) {
		t.Errorf("Delete() of a session that is not saved = %v", err)
	}
	if got := len(sessionsOf(t, SessionFilter{Workspace: workspace}).Sessions); got != len(ids) {
		t.Errorf("%d sessions are left, want %d", got, len(ids))
	}
	for _, dir := range []string{"sessions/unlisted", "sessions/keep", "shadow"} {
		if !exists(t, filepath.Join(workspace, ".muxon", filepath.FromSlash(dir))) {
			t.Errorf("%s is gone", dir)
		}
	}
}

func TestDeleteThatLeavesFiles(t *testing.T) {
	for _, tt := range []struct {
		name string
		// block makes deleting the files fail, and says what the error has to name.
		block func(t *testing.T, s *Session) (named string, unblock func())
	}{
		{"a link in place of the folder", func(t *testing.T, s *Session) (string, func()) {
			away := filepath.Join(t.TempDir(), "away")
			if err := os.Rename(folderOf(s), away); err != nil {
				t.Fatal(err)
			}
			if err := os.Symlink(away, folderOf(s)); err != nil {
				t.Skipf("symlinks unavailable: %v", err)
			}
			return folderOf(s), func() {
				if !exists(t, filepath.Join(away, "trace.jsonl")) {
					t.Error("the target of the link was changed")
				}
				if err := os.Remove(folderOf(s)); err != nil {
					t.Fatal(err)
				}
			}
		}},
		{"the project is not there", func(t *testing.T, s *Session) (string, func()) {
			away := filepath.Join(t.TempDir(), "away")
			if err := os.Rename(s.Workspace(), away); err != nil {
				t.Fatal(err)
			}
			return s.Workspace(), func() {
				if err := os.Rename(away, s.Workspace()); err != nil {
					t.Fatal(err)
				}
			}
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			setupProviders(t, "")
			workspace := filepath.Join(t.TempDir(), "project")
			if err := os.Mkdir(workspace, 0o700); err != nil {
				t.Fatal(err)
			}
			s := noted(t, workspace, "")
			s.Close()
			other := chatIn(t, workspace, "other")
			named, unblock := tt.block(t, s)
			var left *LeftError
			for range 2 {
				if err := Delete(t.Context(), workspace, s.ID()); !errors.As(err, &left) || !strings.Contains(err.Error(), named) {
					t.Fatalf("Delete() = %v", err)
				}
				list := sessionsOf(t, SessionFilter{Workspace: workspace}).Sessions
				if len(list) != 2 || list[0].ID != other.ID() || list[0].Deleted || list[1].ID != s.ID() || !list[1].Deleted || list[1].Title != "" {
					t.Fatalf("sessions = %+v", list)
				}
			}
			if _, _, err := Open(OpenOptions{Workspace: workspace, ID: s.ID()}); !errors.Is(err, director.ErrDeleted) {
				t.Errorf("Open() of what is left = %v", err)
			}
			unblock()
			if err := Delete(t.Context(), workspace, s.ID()); err != nil {
				t.Errorf("the last try: %v", err)
			}
			if got := titles(sessionsOf(t, SessionFilter{Workspace: workspace})); exists(t, folderOf(s)) || !slices.Equal(got, []string{"other"}) {
				t.Errorf("in the end the project has %q, the folder is there: %t", got, exists(t, folderOf(s)))
			}
		})
	}
}

func TestDeleteWithoutFiles(t *testing.T) {
	setupProviders(t, "")
	workspace := t.TempDir()
	s := noted(t, workspace, "")
	if err := DeleteWithoutFiles(t.Context(), workspace, s.ID()); err != nil {
		t.Fatal(err)
	}
	if got := sessionsOf(t, SessionFilter{Workspace: workspace}); len(got.Sessions) > 0 || !exists(t, folderOf(s)) {
		t.Errorf("sessions = %+v, the folder is there: %t", got, exists(t, folderOf(s)))
	}
}

func TestDeleteWhenTheDatabaseFails(t *testing.T) {
	setupProviders(t, "")
	workspace := t.TempDir()
	s := noted(t, workspace, "")
	execute(t, `CREATE TRIGGER stop BEFORE DELETE ON messages BEGIN SELECT RAISE(ABORT, 'zorp'); END`)
	if err := Delete(t.Context(), workspace, s.ID()); err == nil || errors.As(err, new(*LeftError)) || !strings.Contains(err.Error(), "zorp") {
		t.Errorf("Delete() = %v", err)
	}
	if got := titles(sessionsOf(t, SessionFilter{Workspace: workspace})); !slices.Equal(got, []string{"write a note"}) {
		t.Errorf("after the error the project has %q", got)
	}
	if _, past, err := LoadPast(workspace, s.ID()); err != nil || len(past.Messages) == 0 {
		t.Errorf("LoadPast() = %+v, %v", past, err)
	}
	execute(t, `DROP TRIGGER stop`)
	if err := Delete(t.Context(), workspace, s.ID()); err != nil {
		t.Errorf("the second try: %v", err)
	}

	broken := noted(t, workspace, "")
	path, err := db.File()
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(os.RemoveAll(path+"-wal"), os.RemoveAll(path+"-shm"),
		os.WriteFile(path, []byte("not a database, but long enough to be read as one"), 0o600)); err != nil {
		t.Fatal(err)
	}
	if err := Delete(t.Context(), workspace, broken.ID()); err == nil || !exists(t, folderOf(broken)) {
		t.Errorf("Delete() with a broken database = %v, the folder is there: %t", err, exists(t, folderOf(broken)))
	}
}

// meanwhile is a provider that calls do before each reply.
type meanwhile struct {
	*scripted.Provider
	do func()
}

func (p meanwhile) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	p.do()
	return p.Provider.Complete(ctx, req)
}

// wantDeleted runs a goal in s, whose session was deleted elsewhere, and checks that
// nothing of it comes back.
func wantDeleted(t *testing.T, s *Session, text string, p provider.Provider, listed int) {
	t.Helper()
	events := watch(t, s)
	if err := send(t, s, text, p); err != nil {
		t.Fatal(err)
	}
	if done := finished(t, events); done.Error != director.ErrDeleted.Error() || done.Outcome.State != director.StateFailed {
		t.Errorf("the goal ended with %q, %+v", done.Error, done.Outcome)
	}
	if got := sessionsOf(t, SessionFilter{Workspace: s.Workspace()}); len(got.Sessions) != listed || exists(t, folderOf(s)) {
		t.Errorf("sessions = %+v, the folder is there: %t", got, exists(t, folderOf(s)))
	}
	if _, _, err := LoadPast(s.Workspace(), s.ID()); err == nil {
		t.Error("the deleted session can be opened")
	}
}

func TestASessionThatIsDeletedElsewhere(t *testing.T) {
	for _, reopen := range []bool{false, true} {
		setupProviders(t, "")
		s := noted(t, t.TempDir(), "")
		if reopen {
			s.Close()
			s, _ = openSession(t, OpenOptions{Workspace: s.Workspace(), ID: s.ID()})
			s.TrustOnce()
		}
		if err := Delete(t.Context(), s.Workspace(), s.ID()); err != nil {
			t.Fatal(err)
		}
		prov := scripted.New([]provider.Response{{Text: "Hello."}})
		wantDeleted(t, s, "go on", prov, 0)
		wantDeleted(t, s, "please", prov, 0)
		if len(prov.Requests()) > 0 {
			t.Error("the model was asked in a deleted session")
		}
		if _, err := s.Undo(); err == nil {
			t.Error("Undo() in a deleted session = nil")
		}
		if len(s.History()) == 0 {
			t.Error("the conversation is gone from the screen")
		}

		if err := s.Clear(); err != nil {
			t.Fatal(err)
		}
		events := watch(t, s)
		if err := send(t, s, "start over", scripted.New([]provider.Response{{Text: "Sure."}})); err != nil {
			t.Fatal(err)
		}
		if done := finished(t, events); done.Error != "" {
			t.Errorf("a new conversation after clearing: %s", done.Error)
		}
		if got := titles(sessionsOf(t, SessionFilter{Workspace: s.Workspace()})); !slices.Equal(got, []string{"start over"}) {
			t.Errorf("sessions = %q", got)
		}
	}
}

func TestASessionThatIsDeletedElsewhereWhileItRuns(t *testing.T) {
	for _, left := range []bool{false, true} {
		setupProviders(t, "")
		s := emptySession(t, SessionOptions{Trusted: true})
		listed := 0
		remove := func() error { return Delete(t.Context(), s.Workspace(), s.ID()) }
		if left {
			listed = 1
			remove = func() error {
				database, err := db.Open()
				if err != nil {
					return err
				}
				return errors.Join(database.Empty(t.Context(), s.Workspace(), s.ID()), database.Close())
			}
		}
		write := toolCall(t, "write", map[string]string{"path": "notes.zz", "content": "hello"})
		script := scripted.New([]provider.Response{write, write, write, write})
		prov := meanwhile{script, func() {
			if len(script.Requests()) == 1 {
				if err := remove(); err != nil {
					t.Error(err)
				}
			}
		}}
		wantDeleted(t, s, "write a note", prov, listed)
		if got := len(script.Requests()); got != 2 {
			t.Errorf("the model was asked %d times, want 2", got)
		}
		wantDeleted(t, s, "go on", script, listed)
	}
}
