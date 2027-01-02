package db

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"os"
	"slices"
	"strings"
	"testing"
)

// oldDatabase makes a database of an earlier schema version at the shared path. It has
// the session s1 in workspace, which must not have links in its path.
func oldDatabase(t *testing.T, version int, workspace string) {
	t.Helper()
	const chat = `INSERT INTO chats (id, workspace, started_at) VALUES ('s1', '%s', '2026-01-01T00:00:00Z');`
	setup := map[int]string{
		1: schemaV2SQL + "DROP TABLE logs;" + chat,
		2: schemaV2SQL + chat,
		3: schemaV3SQL + `INSERT INTO chats (id, session_id, workspace, started_at) VALUES ('c1', 's1', '%s', '2026-01-01T00:00:00Z');`,
		4: schemaV4SQL + `INSERT INTO chats (id, session_id, workspace, started_at) VALUES ('c1', 's1', '%s', '2026-01-01T00:00:00Z');`,
		5: schemaV5SQL + `INSERT INTO chats (id, session_id, workspace, started_at) VALUES ('c1', 's1', '%s', '2026-01-01T00:00:00Z');`,
		6: schemaV6SQL + `INSERT INTO chats (id, session_id, workspace, started_at) VALUES ('c1', 's1', '%s', '2026-01-01T00:00:00Z');`,
		7: schemaV7SQL + `INSERT INTO chats (id, session_id, workspace, started_at) VALUES ('c1', 's1', '%s', '2026-01-01T00:00:00Z');`,
	}[version]
	path, err := File()
	if err != nil {
		t.Fatal(err)
	}
	old, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = old.Close() }()
	if _, err := old.Exec(strings.Replace(setup, "%s", workspace, 1) + fmt.Sprintf(`
		INSERT INTO messages (chat_id, seq, role, content, created_at) SELECT id, 1, 'user', 'hi', started_at FROM chats;
		PRAGMA user_version = %d`, version)); err != nil {
		t.Fatal(err)
	}
}

// shape lists the columns and indexes of every table. It leaves out the defaults,
// because a column that an upgrade adds needs one even if every insert has a value.
func shape(t *testing.T, database *DB) []string {
	t.Helper()
	rows, err := database.sql.Query(`
		SELECT m.name || '.' || c.name || ' ' || c.type || ' ' || c."notnull"
		FROM sqlite_schema m JOIN pragma_table_info(m.name) c WHERE m.type = 'table'
		UNION ALL SELECT tbl_name || ' ' || name || ' ' || COALESCE(sql, '') FROM sqlite_schema WHERE type = 'index'`)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			t.Fatal(err)
		}
		out = append(out, line)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	slices.Sort(out)
	return out
}

func TestUpgrade(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	fresh := openTest(t)
	if got := scanOne[int](t, fresh, "PRAGMA user_version"); got != schemaVersion {
		t.Errorf("user_version of a new database = %d, want %d", got, schemaVersion)
	}
	want := shape(t, fresh)
	for version := 1; version < schemaVersion; version++ {
		t.Run(fmt.Sprint("version ", version), func(t *testing.T) {
			t.Setenv("MUXON_HOME", t.TempDir())
			workspace := canonicalPath(t.TempDir())
			oldDatabase(t, version, workspace)
			database := openTest(t)
			if got := scanOne[int](t, database, "PRAGMA user_version"); got != schemaVersion {
				t.Errorf("user_version = %d, want %d", got, schemaVersion)
			}
			if got := shape(t, database); !slices.Equal(got, want) {
				t.Errorf("upgraded database:\n%s\n\nnew database:\n%s", strings.Join(got, "\n"), strings.Join(want, "\n"))
			}
			if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"s1=hi"}) {
				t.Errorf("sessions = %q", got)
			}
			id := startChat(t, database, workspace, "s1")
			if got := scanOne[int](t, database, `SELECT COUNT(*) FROM chats WHERE id = ?`, id); got != 1 || scanOne[int](t, database, `SELECT COUNT(*) FROM chats`) != 1 {
				t.Fatalf("resumed chat = %q, want the old one", id)
			}
			if err := database.RecordLog(id, Log{Message: "tool call failed", Source: "patch", Error: "patch rejected"}); err != nil {
				t.Fatalf("RecordLog() after upgrade: %v", err)
			}
			if got := scanOne[string](t, database, `SELECT level || '|' || message || '|' || source || '|' || error FROM logs WHERE chat_id = ?`, id); got != "info|tool call failed|patch|patch rejected" {
				t.Errorf("log = %q", got)
			}
			if err := database.SetArchived(t.Context(), workspace, "s1", true); err != nil {
				t.Errorf("SetArchived() after upgrade: %v", err)
			}
			if err := database.AppendMessages(id, []Message{{Role: "tool", Images: json.RawMessage(`[{"path":"a.png"}]`)}}); err != nil {
				t.Errorf("AppendMessages() after upgrade: %v", err)
			}
			if err := database.AddWorktree(t.Context(), Worktree{Folder: "/w", Root: "/w", Project: workspace, Branch: "b", Commit: "c"}); err != nil {
				t.Errorf("AddWorktree() after upgrade: %v", err)
			}
			if _, err := database.KeepDocument(t.Context(), Document{Project: workspace, Workspace: workspace, Path: "zorp.md"}); err != nil {
				t.Errorf("KeepDocument() after upgrade: %v", err)
			}
			if err := database.AddChatFolder(t.Context(), "/c/1", "/c"); err != nil {
				t.Errorf("AddChatFolder() after upgrade: %v", err)
			}
			said, err := database.Transcript(workspace, "s1")
			if err != nil || len(said.Messages) != 2 || said.Messages[0].Images != nil || string(said.Messages[1].Images) != `[{"path":"a.png"}]` {
				t.Errorf("Transcript() after upgrade = %+v, %v", said, err)
			}
		})
	}
}

func TestUpgradeByManyProcesses(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	for version := 1; version < schemaVersion; version++ {
		t.Setenv("MUXON_HOME", t.TempDir())
		oldDatabase(t, version, "/gone")
		runWriters(t, exe, testWorkspaces(t))
		database := openTest(t)
		if got := scanOne[int](t, database, `SELECT COUNT(*) FROM messages`); got != writerCount*writerRecords+1 {
			t.Errorf("version %d: messages = %d, want %d", version, got, writerCount*writerRecords+1)
		}
	}
}

func TestOpenKeepsANewerDatabase(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := t.TempDir()
	newer := openTest(t)
	if err := execAll(newer, `ALTER TABLE chats ADD COLUMN zorp TEXT NOT NULL DEFAULT 'x'`, fmt.Sprintf(`PRAGMA user_version = %d`, schemaVersion+1)); err != nil {
		t.Fatal(err)
	}
	database := openTest(t)
	say(t, database, workspace, "a", goal("hello"))
	if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"a=hello"}) {
		t.Errorf("sessions = %q", got)
	}
	if got := scanOne[int](t, database, "PRAGMA user_version"); got != schemaVersion+1 {
		t.Errorf("user_version = %d, want %d", got, schemaVersion+1)
	}
}

func execAll(database *DB, statements ...string) error {
	for _, statement := range statements {
		if _, err := database.sql.Exec(statement); err != nil {
			return fmt.Errorf("%s: %w", statement, err)
		}
	}
	return nil
}

// released are the statements that muxon 0.2.0 runs in a goal, with values. It opens a
// database of any later version without a change to it.
var released = []string{
	`INSERT INTO chats (id, session_id, workspace, model, provider, started_at)
		VALUES ('new', 's1', 'W', 'm', 'p', '2026-01-02T00:00:00Z')
		ON CONFLICT(workspace, session_id) DO NOTHING`,
	`INSERT INTO chats (id, session_id, workspace, model, provider, started_at)
		VALUES ('c2', 's2', 'W', 'm', 'p', '2026-01-02T00:00:00Z')
		ON CONFLICT(workspace, session_id) DO NOTHING`,
	`INSERT INTO messages (chat_id, seq, role, content, tool_call_id, name, tool_calls_json, created_at)
		VALUES ('c2', 1, 'user', 'from 0.2.0', NULL, NULL, NULL, '2026-01-02T00:00:00Z')`,
	`INSERT INTO turns (
			chat_id, seq, request_json, response_json,
			input_tokens, output_tokens, cached_tokens, reasoning_tokens,
			cost_usd, latency_ms, prefix_hash, estimated_input_tokens, created_at
		) VALUES ('c2', 1, '{}', '{}', 1, 1, 0, 0, 0.1, 5, 'h', 1, '2026-01-02T00:00:00Z')`,
	`INSERT INTO tool_calls (chat_id, turn_id, name, phase, arguments_json, result, ok, error, created_at)
		VALUES ('c2', 1, 'read', '', '{}', 'x', 1, '', '2026-01-02T00:00:00Z')`,
	`INSERT INTO events (chat_id, seq, kind, payload_json, created_at)
		VALUES ('c2', 1, 'goal', '{}', '2026-01-02T00:00:00Z')`,
	`INSERT INTO logs (chat_id, seq, level, message, source, error, created_at)
		VALUES ('c2', 1, 'info', 'm', 's', '', '2026-01-02T00:00:00Z')`,
	`UPDATE chats SET
			ended_at = '2026-01-02T00:00:01Z',
			outcome = 'done',
			reason = '',
			input_tokens = input_tokens + 1,
			output_tokens = output_tokens + 1,
			cached_tokens = cached_tokens + 0,
			reasoning_tokens = reasoning_tokens + 0,
			cost_usd = cost_usd + 0.1
		WHERE id = 'c2'`,
}

func TestReleasedMuxonUsesAnUpgradedDatabase(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	workspace := canonicalPath(t.TempDir())
	oldDatabase(t, 3, workspace)
	database := openTest(t)
	if err := database.SetArchived(t.Context(), workspace, "s1", true); err != nil {
		t.Fatal(err)
	}
	for _, statement := range released {
		if err := execAll(database, strings.ReplaceAll(statement, "'W'", "'"+workspace+"'")); err != nil {
			t.Error(err)
		}
	}
	if got := scanOne[string](t, database, `SELECT id FROM chats WHERE workspace = ? AND session_id = ?`, workspace, "s1"); got != "c1" {
		t.Errorf("chat of the old session = %q", got)
	}
	if got := scanOne[int](t, database, `SELECT COALESCE(MAX(seq), 0) + 1 FROM messages WHERE chat_id = ?`, "c1"); got != 2 {
		t.Errorf("next message of the old session = %d, want 2", got)
	}
	if got := listed(t, database, SessionQuery{Workspace: workspace}); !slices.Equal(got, []string{"s2=from 0.2.0"}) {
		t.Errorf("sessions = %q", got)
	}
	if got := listed(t, database, SessionQuery{Workspace: workspace, Archived: true}); !slices.Equal(got, []string{"s1=hi"}) {
		t.Errorf("archived sessions = %q", got)
	}
}
