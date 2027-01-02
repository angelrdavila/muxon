// Package db is the machine's muxon database: one SQLite file in the muxon home
// folder, shared by every workspace and every running muxon. Chat transcripts and
// loop steps are the first tables; other saved state can move here later.
package db

import (
	"cmp"
	"context"
	"crypto/rand"
	"database/sql"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"modernc.org/sqlite"
	sqlite3 "modernc.org/sqlite/lib"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/incognito"
	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

//go:embed schema.sql
var schemaSQL string

const (
	schemaVersion = 8

	fileName      = "muxon.sqlite"
	busyTimeout   = 10 * time.Second
	openRetryWait = 20 * time.Millisecond
)

// ErrNoSession means that a workspace has no stored session with that id.
var ErrNoSession = errors.New("no such session is saved")

// openMu serializes Open within the process. On POSIX systems, closing the
// descriptor that creates the file would drop the SQLite locks that another
// connection of this process holds on it.
var openMu sync.Mutex

// File returns the database path in the muxon home folder.
func File() (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", fmt.Errorf("find muxon home: %w", err)
	}
	return filepath.Abs(filepath.Join(home, fileName))
}

// DB is the open database.
type DB struct {
	sql *sql.DB
}

// Chat describes one session of one workspace.
type Chat struct {
	// ID is the chat id, if the session was stored before. See [DB.StartChat].
	ID        string
	SessionID string
	Workspace string
	Model     string
	Provider  string
}

// Message is one transcript row.
type Message struct {
	Role       string
	Content    string
	ToolCallID string
	Name       string
	ToolCalls  json.RawMessage
	// Images says where the pictures of the message are.
	Images json.RawMessage
}

// Turn is one model call, including the context that was sent.
type Turn struct {
	Request              json.RawMessage
	Response             json.RawMessage
	InputTokens          int
	OutputTokens         int
	CachedTokens         int
	ReasoningTokens      int
	CostUSD              float64
	Latency              time.Duration
	PrefixHash           string
	EstimatedInputTokens int
}

// ToolCall is one executed or rejected tool call.
type ToolCall struct {
	TurnID    int64
	Name      string
	Phase     string
	Arguments json.RawMessage
	Result    string
	OK        bool
	Error     string
}

// Event is one loop fact that is not a message or a turn.
type Event struct {
	Kind    string
	Payload json.RawMessage
}

// Log is one application log entry tied to a chat session.
type Log struct {
	Level   string
	Message string
	Source  string
	Error   string
}

// Summary closes a chat with the totals from the runs that used it.
type Summary struct {
	Outcome         string
	Reason          string
	InputTokens     int
	OutputTokens    int
	CachedTokens    int
	ReasoningTokens int
	CostUSD         float64
}

// Open opens the database, creating it for the owner only and applying the schema
// when needed. It is safe to call from several processes at once.
func Open() (*DB, error) {
	path, err := File()
	if err != nil {
		return nil, err
	}
	return OpenAt(path)
}

// OpenFor is Open for what belongs to a workspace or project. An incognito chat has a database of
// its own, which is deleted with the chat.
func OpenFor(folder string) (*DB, error) {
	home, err := incognito.Home(canonicalPath(folder))
	if err != nil {
		return nil, fmt.Errorf("find the database: %w", err)
	}
	return OpenAt(filepath.Join(home, fileName))
}

// OpenAt is Open for a database outside the muxon home folder.
func OpenAt(path string) (*DB, error) {
	path, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("database path: %w", err)
	}
	openMu.Lock()
	defer openMu.Unlock()
	if err := createPrivate(path); err != nil {
		return nil, fmt.Errorf("create database: %w", err)
	}
	deadline := time.Now().Add(busyTimeout)
	for {
		d, err := connect(path)
		if err == nil {
			return d, nil
		}
		if !isBusy(err) || time.Now().After(deadline) {
			return nil, fmt.Errorf("open database %s: %w", path, err)
		}
		time.Sleep(openRetryWait)
	}
}

// createPrivate makes path, and its folder if missing, accessible to the owner
// only. SQLite gives the -wal and -shm files the mode of the database file.
func createPrivate(path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600)
	if errors.Is(err, fs.ErrExist) {
		return os.Chmod(path, 0o600)
	}
	if err != nil {
		return err
	}
	return f.Close()
}

func connect(path string) (*DB, error) {
	sqlDB, err := sql.Open("sqlite", dataSource(path))
	if err != nil {
		return nil, err
	}
	sqlDB.SetMaxOpenConns(1)
	d := &DB{sql: sqlDB}
	if err := d.migrate(); err != nil {
		_ = sqlDB.Close()
		return nil, err
	}
	return d, nil
}

// dataSource returns the DSN for path. The driver applies its settings to every
// new connection, the busy timeout first. Transactions begin immediate because a
// deferred one that reads before it writes can fail without waiting.
func dataSource(path string) string {
	slashed := filepath.ToSlash(path)
	if !strings.HasPrefix(slashed, "/") {
		slashed = "/" + slashed
	}
	settings := url.Values{
		"_busy_timeout": {fmt.Sprint(busyTimeout.Milliseconds())},
		"_foreign_keys": {"on"},
		"_journal_mode": {"WAL"},
		"_synchronous":  {"NORMAL"},
		"_txlock":       {"immediate"},
	}
	return (&url.URL{Scheme: "file", Path: slashed, RawQuery: settings.Encode()}).String()
}

// isBusy reports whether err is lock contention. SQLite does not apply the busy
// timeout to every step of the first switch to WAL.
func isBusy(err error) bool {
	var sqliteErr *sqlite.Error
	return errors.As(err, &sqliteErr) && sqliteErr.Code()&0xff == sqlite3.SQLITE_BUSY
}

// Close closes the database.
func (d *DB) Close() error {
	if d == nil || d.sql == nil {
		return nil
	}
	return d.sql.Close()
}

// migrate creates the tables of a new database, or upgrades an older one. A database of
// a newer muxon stays as it is.
func (d *DB) migrate() error {
	version, err := userVersion(d.sql)
	if err != nil || version >= schemaVersion {
		return err
	}
	return d.tx(func(tx *sql.Tx) error {
		version, err := userVersion(tx)
		if err != nil || version >= schemaVersion {
			return err
		}
		scripts := []string{schemaSQL}
		if version > 0 {
			scripts = upgrades[version-1:]
		}
		for _, script := range scripts {
			if err := execScript(tx, script); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(fmt.Sprintf("PRAGMA user_version = %d", schemaVersion)); err != nil {
			return fmt.Errorf("set schema version: %w", err)
		}
		return nil
	})
}

// upgrades has one script per schema version, which takes a database to the next one.
// The first is for version 1. A new version needs a script here and the same change in
// schema.sql. An older muxon keeps using an upgraded database, so a script may only add
// tables, indexes, and columns that are optional or have a default. A script that was
// released must not change.
//
// Until version 2, a database belonged to one workspace and the session id was the chat
// id. One of those is at the shared path when the workspace was the user's home folder.
var upgrades = [schemaVersion - 1]string{
	`CREATE TABLE IF NOT EXISTS logs (
		id INTEGER PRIMARY KEY,
		chat_id TEXT NOT NULL REFERENCES chats(id),
		seq INTEGER NOT NULL,
		level TEXT NOT NULL DEFAULT 'info',
		message TEXT NOT NULL DEFAULT '',
		source TEXT NOT NULL DEFAULT '',
		error TEXT NOT NULL DEFAULT '',
		created_at TEXT NOT NULL,
		UNIQUE (chat_id, seq)
	)`,
	`ALTER TABLE chats ADD COLUMN session_id TEXT NOT NULL DEFAULT '';
	UPDATE chats SET session_id = id;
	CREATE UNIQUE INDEX IF NOT EXISTS chats_session ON chats (workspace, session_id);
	CREATE INDEX IF NOT EXISTS chats_recent ON chats (workspace, started_at DESC)`,
	`ALTER TABLE chats ADD COLUMN archived_at TEXT`,
	`ALTER TABLE messages ADD COLUMN images_json TEXT CHECK (images_json IS NULL OR json_valid(images_json))`,
	`CREATE TABLE IF NOT EXISTS worktrees (
		folder TEXT PRIMARY KEY,
		root TEXT NOT NULL,
		project TEXT NOT NULL,
		branch TEXT NOT NULL,
		commit_id TEXT NOT NULL,
		trusted INTEGER NOT NULL DEFAULT 0,
		created_at TEXT NOT NULL,
		setup_at TEXT
	);
	CREATE INDEX IF NOT EXISTS worktrees_project ON worktrees (project)`,
	`CREATE TABLE IF NOT EXISTS documents (
			id TEXT PRIMARY KEY,
			project TEXT NOT NULL,
			path TEXT NOT NULL,
			workspace TEXT NOT NULL,
			title TEXT NOT NULL DEFAULT '',
			folder TEXT NOT NULL DEFAULT '',
			session_id TEXT NOT NULL DEFAULT '',
			created_at TEXT NOT NULL,
			updated_at TEXT NOT NULL,
			UNIQUE (project, path)
	);
	CREATE TABLE IF NOT EXISTS document_folders (
			project TEXT NOT NULL,
			name TEXT NOT NULL,
			created_at TEXT NOT NULL,
			PRIMARY KEY (project, name)
	);
	CREATE TABLE IF NOT EXISTS document_projects (
			project TEXT PRIMARY KEY,
			imported_at TEXT NOT NULL
	);
	CREATE TABLE IF NOT EXISTS mockup_copies (
			workspace TEXT NOT NULL,
			name TEXT NOT NULL,
			digest TEXT NOT NULL,
			PRIMARY KEY (workspace, name)
	)`,
	`CREATE TABLE IF NOT EXISTS chat_folders (
			folder TEXT PRIMARY KEY,
			parent TEXT NOT NULL,
			created_at TEXT NOT NULL
	);
	CREATE INDEX IF NOT EXISTS chat_folders_parent ON chat_folders (parent)`,
}

// rowQuerier is the database or a transaction.
type rowQuerier interface {
	QueryRow(query string, args ...any) *sql.Row
	QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row
}

func userVersion(q rowQuerier) (int, error) {
	var version int
	if err := q.QueryRow("PRAGMA user_version").Scan(&version); err != nil {
		return 0, fmt.Errorf("read schema version: %w", err)
	}
	return version, nil
}

// StartChat returns the chat id of a session, storing the chat if the workspace
// has none for that session yet, and restoring it if it is archived. Session ids are
// only unique within a workspace, so the methods that add to a chat take the chat id.
// It returns [ErrNoSession] when [Chat.ID] is set and that chat was deleted.
func (d *DB) StartChat(c Chat) (string, error) {
	workspace := canonicalPath(c.Workspace)
	var id string
	err := d.tx(func(tx *sql.Tx) error {
		if c.ID != "" {
			if err := checkChat(tx, c.ID); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(`
			INSERT INTO chats (id, session_id, workspace, model, provider, started_at)
			VALUES (?, ?, ?, ?, ?, ?)
			ON CONFLICT(workspace, session_id) DO UPDATE SET outcome = NULL, archived_at = NULL`,
			rand.Text(), c.SessionID, workspace, c.Model, c.Provider, now()); err != nil {
			return err
		}
		return tx.QueryRow(`SELECT id FROM chats WHERE workspace = ? AND session_id = ?`,
			workspace, c.SessionID).Scan(&id)
	})
	return id, err
}

// AppendToSession adds rows to the transcript of a session outside of a run. A
// session that was never stored, or was deleted, stays that way.
func (d *DB) AppendToSession(workspace, sessionID string, msgs []Message) error {
	var id string
	err := d.sql.QueryRow(`SELECT id FROM chats WHERE workspace = ? AND session_id = ? AND outcome IS NOT ?`,
		canonicalPath(workspace), sessionID, DeletedOutcome).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("find chat: %w", err)
	}
	return d.AppendMessages(id, msgs)
}

// canonicalPath resolves links, so that one folder reached by two paths is one
// workspace. Of a folder that is gone, it resolves the part that still exists, so that
// its sessions are still found. Of one that can't be reached, it takes what muxon remembers.
func canonicalPath(path string) string {
	resolved, err := filepath.EvalSymlinks(path)
	if err == nil {
		return resolved
	}
	if remembered := reach.Resolved(path); remembered != path && remembered != filepath.Clean(path) {
		return remembered
	}
	if parent := filepath.Dir(path); parent != path && errors.Is(err, fs.ErrNotExist) {
		return filepath.Join(canonicalPath(parent), filepath.Base(path))
	}
	return path
}

// ClearedRole marks the place in a transcript where the user cleared the chat.
const ClearedRole = "cleared"

// ContextKind is the kind of an [Event] that tells how full the context of the model is.
const ContextKind = "context"

// Transcript is what a session said, since the user last cleared it.
type Transcript struct {
	// ChatID is empty when the session was never stored.
	ChatID   string
	Messages []Message
	// Outcome is how the last run ended. It is empty after a crash, and
	// [DeletedOutcome] after [DB.Empty].
	Outcome string
	// Context is the payload of the last event of [ContextKind], or nil.
	Context json.RawMessage
}

// Transcript returns the stored conversation of a session. A session that was
// never stored has no messages.
func (d *DB) Transcript(workspace, sessionID string) (Transcript, error) {
	var out Transcript
	var outcome sql.NullString
	err := d.sql.QueryRow(`SELECT id, outcome FROM chats WHERE workspace = ? AND session_id = ?`,
		canonicalPath(workspace), sessionID).Scan(&out.ChatID, &outcome)
	if errors.Is(err, sql.ErrNoRows) {
		return out, nil
	}
	if err != nil {
		return out, fmt.Errorf("find chat: %w", err)
	}
	out.Outcome = outcome.String
	if out.Context, err = d.lastContext(out.ChatID); err != nil {
		return out, err
	}
	rows, err := d.sql.Query(`
		SELECT role, content, COALESCE(tool_call_id, ''), COALESCE(name, ''), COALESCE(tool_calls_json, ''), COALESCE(images_json, '')
		FROM messages
		WHERE chat_id = ? AND seq > (SELECT COALESCE(MAX(seq), 0) FROM messages WHERE chat_id = ? AND role = ?)
		ORDER BY seq`, out.ChatID, out.ChatID, ClearedRole)
	if err != nil {
		return out, fmt.Errorf("read messages: %w", err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var msg Message
		var calls, images string
		if err := rows.Scan(&msg.Role, &msg.Content, &msg.ToolCallID, &msg.Name, &calls, &images); err != nil {
			return out, fmt.Errorf("read message: %w", err)
		}
		if calls != "" {
			msg.ToolCalls = json.RawMessage(calls)
		}
		if images != "" {
			msg.Images = json.RawMessage(images)
		}
		out.Messages = append(out.Messages, msg)
	}
	return out, rows.Err()
}

// lastContext returns the newest context of a chat, or nil if there is none since the user
// last cleared it.
func (d *DB) lastContext(chatID string) (json.RawMessage, error) {
	var payload, at, cleared string
	err := d.sql.QueryRow(`
		SELECT payload_json, created_at,
			COALESCE((SELECT created_at FROM messages WHERE chat_id = ? AND role = ? ORDER BY seq DESC LIMIT 1), '')
		FROM events WHERE chat_id = ? AND kind = ? ORDER BY seq DESC LIMIT 1`,
		chatID, ClearedRole, chatID, ContextKind).Scan(&payload, &at, &cleared)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("read context: %w", err)
	}
	if cleared != "" {
		written, err := time.Parse(time.RFC3339Nano, at)
		if err != nil {
			return nil, fmt.Errorf("read context: %w", err)
		}
		end, err := time.Parse(time.RFC3339Nano, cleared)
		if err != nil {
			return nil, fmt.Errorf("read context: %w", err)
		}
		if !written.After(end) {
			return nil, nil
		}
	}
	return json.RawMessage(payload), nil
}

// SessionQuery says which sessions [DB.Sessions] returns.
type SessionQuery struct {
	Workspace string
	// Archived asks for the archived sessions instead of the others.
	Archived bool
	// Limit is how many sessions to return at most. 0 means all of them.
	Limit int
	// Include are the ids of sessions that are returned even if [SessionQuery.Limit]
	// others are newer. They take the place of those. It does not bring back one that
	// [SessionQuery.Archived] leaves out.
	Include []string
	// Remembered takes the path of Workspace without links from [reach.Resolved], and does not ask
	// the system again.
	Remembered bool
}

// project returns the folder as the database names it.
func (q SessionQuery) project() string {
	if q.Remembered {
		return reach.Resolved(q.Workspace)
	}
	return canonicalPath(q.Workspace)
}

// SavedSession describes a stored session without its transcript.
type SavedSession struct {
	SessionID string
	// Goal is the start of the first goal since the user last cleared the chat. It is
	// empty when there is none.
	Goal string
	// Active is when something was last added to the session.
	Active time.Time
	// Deleted is set after [DB.Empty].
	Deleted bool
	// Folder and Branch are those of the worktree that the session works in. They are empty
	// if it works in the project itself.
	Folder, Branch string
	// Project is the folder of the project that lists the session.
	Project string
	// Archived is set for a session that the user archived.
	Archived bool
}

// goalStart is how many characters of a goal [DB.Sessions] returns.
const goalStart = 200

// ofProject is a condition for the chats of a project, also those in its worktrees. For the
// folder of [DB.ChatFolders], it is one for the chats without a project. It takes the folder
// three times.
const ofProject = `(workspace = ? OR workspace IN (SELECT folder FROM worktrees WHERE project = ? UNION ALL SELECT folder FROM chat_folders WHERE parent = ?))`

// Sessions returns the stored sessions of a workspace and its worktrees, the last used one
// first.
func (d *DB) Sessions(ctx context.Context, q SessionQuery) ([]SavedSession, error) {
	project := q.project()
	return d.sessions(ctx, q, ofProject, project, project, project)
}

// below is a condition for the chats that work in one of several folders, or in a folder
// inside of it, without those that have no project. It takes the folders as JSON and the
// separator of paths.
const below = `workspace NOT IN (SELECT folder FROM chat_folders) AND EXISTS (SELECT 1 FROM json_each(?) WHERE workspace = value OR substr(workspace, 1, length(value) + 1) = value || ?)`

// SessionsIn returns the stored sessions that work in each of these folders or below it: the
// last used one first, and those that are archived at the end. One that works below several of
// the folders is only in the innermost.
func (d *DB) SessionsIn(ctx context.Context, folders []string) (map[string][]SavedSession, error) {
	names := make([]string, len(folders))
	for i, folder := range folders {
		names[i] = canonicalPath(folder)
	}
	list, err := json.Marshal(names)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	out, separator := map[string][]SavedSession{}, string(filepath.Separator)
	for _, archived := range []bool{false, true} {
		saved, err := d.sessions(ctx, SessionQuery{Archived: archived}, below, string(list), separator)
		if err != nil {
			return nil, err
		}
		for _, s := range saved {
			at, innermost := cmp.Or(s.Folder, s.Project), -1
			for i, name := range names {
				if (at == name || strings.HasPrefix(at, name+separator)) && (innermost < 0 || len(name) > len(names[innermost])) {
					innermost = i
				}
			}
			if innermost >= 0 {
				out[folders[innermost]] = append(out[folders[innermost]], s)
			}
		}
	}
	return out, nil
}

// sessions returns the chats for which condition holds. It ignores the workspace of q.
func (d *DB) sessions(ctx context.Context, q SessionQuery, condition string, values ...any) ([]SavedSession, error) {
	limit := q.Limit
	if limit <= 0 {
		limit = -1
	}
	include, err := json.Marshal(append([]string{}, q.Include...))
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	rows, err := d.sql.QueryContext(ctx, `
		WITH listed AS (
			SELECT id, session_id, workspace, outcome IS ? AS deleted, MAX(rtrim(started_at, 'Z'), rtrim(COALESCE(ended_at, ''), 'Z'), COALESCE((
				SELECT rtrim(created_at, 'Z') FROM messages WHERE chat_id = chats.id ORDER BY seq DESC LIMIT 1), '')) AS active
			FROM chats WHERE `+condition+` AND (archived_at IS NOT NULL) = ?
			ORDER BY session_id IN (SELECT value FROM json_each(?)) DESC, active DESC, session_id DESC LIMIT ?
		)
		SELECT session_id, active || 'Z', deleted, COALESCE((
			SELECT substr(content, 1, ?) FROM messages
			WHERE chat_id = listed.id AND role = 'user' AND name IS NULL
				AND seq > (SELECT COALESCE(MAX(seq), 0) FROM messages WHERE chat_id = listed.id AND role = ?)
			ORDER BY seq LIMIT 1), ''), COALESCE(w.folder, ''), COALESCE(w.branch, ''), COALESCE(w.project, c.parent, workspace)
		FROM listed LEFT JOIN worktrees w ON w.folder = workspace LEFT JOIN chat_folders c ON c.folder = workspace ORDER BY active DESC, session_id DESC`,
		slices.Concat([]any{DeletedOutcome}, values, []any{q.Archived, string(include), limit, goalStart, ClearedRole})...)
	if err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []SavedSession
	for rows.Next() {
		s := SavedSession{Archived: q.Archived}
		var active string
		if err := rows.Scan(&s.SessionID, &active, &s.Deleted, &s.Goal, &s.Folder, &s.Branch, &s.Project); err != nil {
			return nil, fmt.Errorf("list sessions: %w", err)
		}
		if s.Active, err = time.Parse(time.RFC3339Nano, active); err != nil {
			return nil, fmt.Errorf("list sessions: session %s: %w", s.SessionID, err)
		}
		out = append(out, s)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("list sessions: %w", err)
	}
	return out, nil
}

// CountArchived returns how many sessions of a workspace and its worktrees are archived. It only
// uses what q says about the workspace.
func (d *DB) CountArchived(ctx context.Context, q SessionQuery) (int, error) {
	var count int
	project := q.project()
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM chats WHERE `+ofProject+` AND archived_at IS NOT NULL`,
		project, project, project).Scan(&count)
	if err != nil {
		return 0, fmt.Errorf("count archived sessions: %w", err)
	}
	return count, nil
}

// SetArchived archives a session or restores it. Its transcript stays as it is. It
// returns [ErrNoSession] when the session is not stored.
func (d *DB) SetArchived(ctx context.Context, workspace, sessionID string, archived bool) error {
	var at any
	if archived {
		at = now()
	}
	res, err := d.sql.ExecContext(ctx, `UPDATE chats SET archived_at = ? WHERE workspace = ? AND session_id = ?`,
		at, canonicalPath(workspace), sessionID)
	if err != nil {
		return fmt.Errorf("archive or restore session %s: %w", sessionID, err)
	}
	found, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("archive or restore session %s: %w", sessionID, err)
	}
	if found == 0 {
		return fmt.Errorf("%w: %s in %s", ErrNoSession, sessionID, workspace)
	}
	return nil
}

// AppendMessages adds transcript rows in order.
func (d *DB) AppendMessages(chatID string, msgs []Message) error {
	if len(msgs) == 0 {
		return nil
	}
	return d.addTo(chatID, func(tx *sql.Tx) error {
		seq, err := nextSeq(tx, "messages", chatID)
		if err != nil {
			return err
		}
		for _, msg := range msgs {
			calls := msg.ToolCalls
			if len(calls) == 0 {
				calls = nil
			} else {
				calls = security.RedactJSON(calls)
			}
			_, err := tx.Exec(`
				INSERT INTO messages (chat_id, seq, role, content, tool_call_id, name, tool_calls_json, images_json, created_at)
				VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
				chatID, seq, msg.Role, redact(msg.Content), nullIfEmpty(msg.ToolCallID), nullIfEmpty(msg.Name), nullRaw(calls), nullRaw(msg.Images), now())
			if err != nil {
				return err
			}
			seq++
		}
		return nil
	})
}

// RecordTurn stores one model call and returns its row id.
func (d *DB) RecordTurn(chatID string, turn Turn) (int64, error) {
	var id int64
	err := d.addTo(chatID, func(tx *sql.Tx) error {
		seq, err := nextSeq(tx, "turns", chatID)
		if err != nil {
			return err
		}
		res, err := tx.Exec(`
			INSERT INTO turns (
				chat_id, seq, request_json, response_json,
				input_tokens, output_tokens, cached_tokens, reasoning_tokens,
				cost_usd, latency_ms, prefix_hash, estimated_input_tokens, created_at
			) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			chatID, seq, string(security.RedactJSON(turn.Request)), string(security.RedactJSON(turn.Response)),
			turn.InputTokens, turn.OutputTokens, turn.CachedTokens, turn.ReasoningTokens,
			turn.CostUSD, turn.Latency.Milliseconds(), turn.PrefixHash, turn.EstimatedInputTokens, now())
		if err != nil {
			return err
		}
		id, err = res.LastInsertId()
		return err
	})
	return id, err
}

// RecordTool stores one tool call and its result.
func (d *DB) RecordTool(chatID string, call ToolCall) error {
	args := call.Arguments
	if len(args) == 0 {
		args = json.RawMessage(`{}`)
	}
	ok := 0
	if call.OK {
		ok = 1
	}
	var turn any
	if call.TurnID > 0 {
		turn = call.TurnID
	}
	return d.addTo(chatID, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			INSERT INTO tool_calls (chat_id, turn_id, name, phase, arguments_json, result, ok, error, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`,
			chatID, turn, call.Name, call.Phase, string(security.RedactJSON(args)), redact(call.Result), ok, redact(call.Error), now())
		return err
	})
}

// RecordEvent stores one loop fact.
func (d *DB) RecordEvent(chatID string, ev Event) error {
	payload := ev.Payload
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	return d.addTo(chatID, func(tx *sql.Tx) error {
		seq, err := nextSeq(tx, "events", chatID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`
			INSERT INTO events (chat_id, seq, kind, payload_json, created_at)
			VALUES (?, ?, ?, ?, ?)`,
			chatID, seq, ev.Kind, string(security.RedactJSON(payload)), now())
		return err
	})
}

// RecordLog stores one application log entry tied to a chat session.
func (d *DB) RecordLog(chatID string, log Log) error {
	level := log.Level
	if level == "" {
		level = "info"
	}
	return d.addTo(chatID, func(tx *sql.Tx) error {
		seq, err := nextSeq(tx, "logs", chatID)
		if err != nil {
			return err
		}
		_, err = tx.Exec(`
			INSERT INTO logs (chat_id, seq, level, message, source, error, created_at)
			VALUES (?, ?, ?, ?, ?, ?, ?)`,
			chatID, seq, level, redact(log.Message), log.Source, redact(log.Error), now())
		return err
	})
}

// FinishChat adds this run's totals and records how the chat ended.
func (d *DB) FinishChat(chatID string, sum Summary) error {
	return d.addTo(chatID, func(tx *sql.Tx) error {
		_, err := tx.Exec(`
			UPDATE chats SET
				ended_at = ?,
				outcome = ?,
				reason = ?,
				input_tokens = input_tokens + ?,
				output_tokens = output_tokens + ?,
				cached_tokens = cached_tokens + ?,
				reasoning_tokens = reasoning_tokens + ?,
				cost_usd = cost_usd + ?
			WHERE id = ?`,
			now(), sum.Outcome, sum.Reason,
			sum.InputTokens, sum.OutputTokens, sum.CachedTokens, sum.ReasoningTokens, sum.CostUSD,
			chatID)
		return err
	})
}

func execScript(tx *sql.Tx, script string) error {
	for _, stmt := range strings.Split(script, ";") {
		stmt = strings.TrimSpace(stmt)
		if stmt == "" {
			continue
		}
		if _, err := tx.Exec(stmt); err != nil {
			return fmt.Errorf("apply schema: %w", err)
		}
	}
	return nil
}

func (d *DB) tx(fn func(*sql.Tx) error) error {
	tx, err := d.sql.Begin()
	if err != nil {
		return err
	}
	if err := fn(tx); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
}

// addTo runs fn, which adds to a chat, in a transaction. It returns [ErrNoSession] when
// the chat was deleted meanwhile, which another muxon can do.
func (d *DB) addTo(chatID string, fn func(*sql.Tx) error) error {
	return d.tx(func(tx *sql.Tx) error {
		if err := checkChat(tx, chatID); err != nil {
			return err
		}
		return fn(tx)
	})
}

func nextSeq(tx *sql.Tx, table, chatID string) (int, error) {
	query := map[string]string{
		"messages": "SELECT COALESCE(MAX(seq), 0) + 1 FROM messages WHERE chat_id = ?",
		"turns":    "SELECT COALESCE(MAX(seq), 0) + 1 FROM turns WHERE chat_id = ?",
		"events":   "SELECT COALESCE(MAX(seq), 0) + 1 FROM events WHERE chat_id = ?",
		"logs":     "SELECT COALESCE(MAX(seq), 0) + 1 FROM logs WHERE chat_id = ?",
	}[table]
	if query == "" {
		return 0, fmt.Errorf("unknown sequence table %q", table)
	}
	var seq int
	err := tx.QueryRow(query, chatID).Scan(&seq)
	return seq, err
}

func redact(s string) string {
	return security.RedactSecrets(s)
}

func nullIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

func nullRaw(raw json.RawMessage) any {
	if len(raw) == 0 {
		return nil
	}
	return string(raw)
}

// now returns the time as the tables have it: in UTC, without zeros at the end of the fraction.
// So as texts, 13.62Z comes after 13.6234Z. Compare rtrim(time, 'Z') in SQL, which has the right
// order.
func now() string {
	return time.Now().UTC().Format(time.RFC3339Nano)
}
