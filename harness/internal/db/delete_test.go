package db

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// record stores something of every kind for a session, with text in it, and returns the
// chat id.
func record(t *testing.T, database *DB, workspace, session, text string) string {
	t.Helper()
	say(t, database, workspace, session, goal(text))
	id := startChat(t, database, workspace, session)
	quoted, err := json.Marshal(text)
	if err != nil {
		t.Fatal(err)
	}
	turn, err := database.RecordTurn(id, Turn{Request: quoted, Response: quoted})
	if err != nil {
		t.Fatal(err)
	}
	if err := errors.Join(
		database.RecordTool(id, ToolCall{TurnID: turn, Name: "read", Arguments: quoted, Result: text, OK: true}),
		database.RecordEvent(id, Event{Kind: "goal", Payload: quoted}),
		database.RecordLog(id, Log{Message: text, Error: text}),
		database.FinishChat(id, Summary{Outcome: "done", Reason: "ok"}),
	); err != nil {
		t.Fatal(err)
	}
	return id
}

// rowsOf counts the rows of each chat in every table, as "table chat". It fails for a
// table that does not say which chat a row belongs to: then Delete can't empty it. The tables
// of worktrees and of chat folders are left out, because they describe folders, which are no
// part of this package.
func rowsOf(t *testing.T, database *DB) map[string]int {
	t.Helper()
	columns := map[string]string{"chats": "id"}
	rows, err := database.sql.Query(`
		SELECT t.name, COALESCE((SELECT k."from" FROM pragma_foreign_key_list(t.name) AS k WHERE k."table" = 'chats'), '')
		FROM sqlite_schema AS t WHERE t.type = 'table' AND t.name NOT LIKE 'sqlite_%' AND t.name NOT IN ('worktrees', 'chat_folders')
			-- Documents belong to the project, so they stay when a session is deleted.
			AND t.name NOT LIKE 'document%' AND t.name <> 'mockup_copies'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var table, column string
		if err := rows.Scan(&table, &column); err != nil {
			t.Fatal(err)
		}
		if column == "" && table != "chats" {
			t.Errorf("the table %s does not refer to chats; make DB.Delete remove what a session has there", table)
			continue
		}
		if table != "chats" {
			columns[table] = column
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	counts := map[string]int{}
	for table, column := range columns {
		chats, err := database.sql.Query(fmt.Sprintf(`SELECT %s, COUNT(*) FROM %s GROUP BY 1`, column, table))
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for chats.Next() {
			var chat string
			var count int
			if err := chats.Scan(&chat, &count); err != nil {
				t.Fatal(err)
			}
			counts[table+" "+chat] = count
			found++
		}
		if err := errors.Join(chats.Err(), chats.Close()); err != nil {
			t.Fatal(err)
		}
		if found == 0 {
			t.Errorf("the test stores nothing in the table %s", table)
		}
	}
	return counts
}

func TestDeleteEveryTableOfOneSession(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprintf("stays listed %t", keep), func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			workspace, other := t.TempDir(), t.TempDir()
			database := openTest(t)
			record(t, database, workspace, "b", "before")
			gone := record(t, database, workspace, "a", "deleted")
			record(t, database, workspace, "a", "deleted")
			record(t, database, other, "a", "elsewhere")
			record(t, database, workspace, "c", "after")
			if err := database.SetArchived(t.Context(), workspace, "a", true); err != nil {
				t.Fatal(err)
			}
			want := rowsOf(t, database)
			if len(want) != 4*6 {
				t.Fatalf("stored %v", want)
			}
			maps.DeleteFunc(want, func(row string, _ int) bool {
				return strings.HasSuffix(row, " "+gone) && (!keep || !strings.HasPrefix(row, "chats "))
			})

			remove, listedAfter := database.Delete, []string(nil)
			if keep {
				remove, listedAfter = database.Empty, []string{"a="}
			}
			if err := remove(t.Context(), workspace, "a"); err != nil {
				t.Fatal(err)
			}
			if got := rowsOf(t, database); !maps.Equal(got, want) {
				t.Errorf("rows = %v, want %v", got, want)
			}
			if got := listed(t, database, SessionQuery{Workspace: workspace, Archived: true}); !slices.Equal(got, listedAfter) {
				t.Errorf("archived sessions = %q, want %q", got, listedAfter)
			}
			if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"c=after", "b=before"}) {
				t.Errorf("sessions = %q", got)
			}
			if got := scanOne[int](t, database, "PRAGMA foreign_keys"); got != 1 {
				t.Error("foreign keys are off after a delete")
			}

			again := remove(t.Context(), workspace, "a")
			if keep && again != nil || !keep && !errors.Is(again, ErrNoSession) {
				t.Errorf("the second time: %v", again)
			}
			if err := database.Delete(t.Context(), workspace, "a"); err != nil && !errors.Is(err, ErrNoSession) {
				t.Error(err)
			}
			if got := listed(t, database, SessionQuery{Workspace: workspace, Archived: true}); len(got) > 0 {
				t.Errorf("in the end %q is listed", got)
			}
		})
	}
}

func TestNothingIsAddedToADeletedSession(t *testing.T) {
	for _, keep := range []bool{false, true} {
		t.Run(fmt.Sprintf("stays listed %t", keep), func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			workspace := t.TempDir()
			database, deleting := openTest(t), openTest(t)
			chat := record(t, database, workspace, "a", "deleted")
			remove := deleting.Delete
			if keep {
				remove = deleting.Empty
			}
			if err := errors.Join(database.CheckChat(chat), remove(t.Context(), workspace, "a")); err != nil {
				t.Fatal(err)
			}
			_, turn := database.RecordTurn(chat, Turn{Request: json.RawMessage(`{}`), Response: json.RawMessage(`{}`)})
			_, start := database.StartChat(Chat{ID: chat, SessionID: "a", Workspace: workspace})
			for name, err := range map[string]error{
				"CheckChat": database.CheckChat(chat), "StartChat": start, "RecordTurn": turn,
				"AppendMessages": database.AppendMessages(chat, []Message{goal("late")}),
				"RecordTool":     database.RecordTool(chat, ToolCall{Name: "read"}),
				"RecordEvent":    database.RecordEvent(chat, Event{Kind: "goal"}),
				"RecordLog":      database.RecordLog(chat, Log{Message: "late"}),
				"FinishChat":     database.FinishChat(chat, Summary{Outcome: "done"}),
			} {
				if !errors.Is(err, ErrNoSession) {
					t.Errorf("%s() = %v", name, err)
				}
			}
			if err := database.AppendToSession(workspace, "a", []Message{goal("late")}); err != nil {
				t.Error(err)
			}
			saved, err := database.Transcript(workspace, "a")
			if err != nil || len(saved.Messages) > 0 || saved.Outcome == "done" {
				t.Errorf("Transcript() = %+v, %v", saved, err)
			}

			say(t, database, workspace, "a", goal("a new conversation"))
			if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"a=a new conversation"}) {
				t.Errorf("after starting over: %q", got)
			}
		})
	}
}

// The other connection keeps the write-ahead log, which SQLite otherwise removes.
func TestDeletedTextIsNotInTheFiles(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := t.TempDir()
	other := openTest(t)
	const secret = "the zorp plan"
	record(t, other, workspace, "a", secret)
	record(t, other, workspace, "b", "kept text")
	record(t, other, workspace, "a", strings.Repeat(secret+" ", 5000))
	files := func(text string) int {
		t.Helper()
		path, err := File()
		if err != nil {
			t.Fatal(err)
		}
		found := 0
		for _, name := range []string{path, path + "-wal"} {
			b, err := os.ReadFile(name)
			if err != nil {
				t.Fatal(err)
			}
			found += bytes.Count(b, []byte(text))
		}
		return found
	}
	if files(secret) == 0 {
		t.Fatal("the test does not find the text before it is deleted")
	}
	database := openTest(t)
	if err := errors.Join(database.Delete(t.Context(), workspace, "a"), database.Close()); err != nil {
		t.Fatal(err)
	}
	if got := files(secret); got != 0 {
		t.Errorf("the files still have the text %d times", got)
	}
	if files("kept text") == 0 {
		t.Error("the text of the other session is gone")
	}
}

func TestDeleteWithTablesOfANewerMuxon(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := t.TempDir()
	database := openTest(t)
	record(t, database, workspace, "a", "deleted")
	if err := execAll(database, `CREATE TABLE "odd ""zorps""" (owner TEXT REFERENCES chats(id))`, `INSERT INTO "odd ""zorps""" SELECT id FROM chats`); err != nil {
		t.Fatal(err)
	}
	if err := database.Empty(t.Context(), workspace, "a"); err != nil {
		t.Fatal(err)
	}
	if got := scanOne[int](t, database, `SELECT COUNT(*) FROM "odd ""zorps"""`); got != 0 {
		t.Errorf("the new table has %d rows", got)
	}

	chat := record(t, database, workspace, "b", "kept")
	if err := execAll(database, `CREATE TABLE notes (turn INTEGER REFERENCES turns(id))`, `INSERT INTO notes SELECT id FROM turns`); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete(t.Context(), workspace, "b"); err == nil || !strings.Contains(err.Error(), "notes") {
		t.Errorf("Delete() with rows that it can't find = %v", err)
	}
	if got := scanOne[int](t, database, `SELECT COUNT(*) FROM messages WHERE chat_id = ?`, chat); got != 1 {
		t.Errorf("after the error, the session has %d messages", got)
	}
}

func TestDeleteThatFailsKeepsEverything(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := t.TempDir()
	database := openTest(t)
	record(t, database, workspace, "a", "kept")
	want := rowsOf(t, database)
	if err := execAll(database, `CREATE TRIGGER stop BEFORE DELETE ON chats BEGIN SELECT RAISE(ABORT, 'zorp'); END`); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete(t.Context(), workspace, "a"); err == nil || !strings.Contains(err.Error(), "zorp") {
		t.Errorf("Delete() = %v", err)
	}
	if got := rowsOf(t, database); !maps.Equal(got, want) {
		t.Errorf("rows = %v, want %v", got, want)
	}
	if err := execAll(database, `DROP TRIGGER stop`); err != nil {
		t.Fatal(err)
	}
	if err := database.Delete(t.Context(), workspace, "a"); err != nil {
		t.Errorf("the second try: %v", err)
	}
}

func TestDeleteInAFolderThatIsGone(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	parent := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(parent, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
	workspace := filepath.Join(link, "deep", "project")
	if err := os.MkdirAll(workspace, 0o750); err != nil {
		t.Fatal(err)
	}
	database := openTest(t)
	record(t, database, workspace, "a", "hello")
	if err := os.RemoveAll(filepath.Join(parent, "deep")); err != nil {
		t.Fatal(err)
	}
	if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"a=hello"}) {
		t.Errorf("sessions = %q", got)
	}
	if err := database.Delete(t.Context(), workspace, "a"); err != nil {
		t.Error(err)
	}
}
