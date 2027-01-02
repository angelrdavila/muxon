package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
)

// DeletedOutcome is the outcome of a session after [DB.Empty].
const DeletedOutcome = "deleted"

// Delete removes everything that is stored about a session. It returns [ErrNoSession]
// when the session is not stored.
func (d *DB) Delete(ctx context.Context, workspace, sessionID string) error {
	return d.erase(ctx, workspace, sessionID, `DELETE FROM chats WHERE id = ?`)
}

// Empty removes the conversation of a session and everything else that is stored about
// its runs, but keeps the session in the list, marked as deleted. Nothing can be added to
// it any more. It returns [ErrNoSession] when the session is not stored.
func (d *DB) Empty(ctx context.Context, workspace, sessionID string) error {
	return d.erase(ctx, workspace, sessionID,
		`UPDATE chats SET outcome = '`+DeletedOutcome+`', reason = NULL WHERE id = ?`)
}

// erase removes the rows of all tables that refer to a chat, and runs last on the chat
// itself. It overwrites what it removes, and empties the write-ahead log, so that the
// text can't be read from the files of the database either.
func (d *DB) erase(ctx context.Context, workspace, sessionID, last string) (err error) {
	defer func() {
		if err != nil {
			err = fmt.Errorf("delete session %s: %w", sessionID, err)
		}
	}()
	conn, err := d.sql.Conn(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	// SQLite would search all tool calls of all sessions for each deleted turn, which
	// takes long enough to make another muxon fail to write. contentTables makes sure that
	// nothing refers to a deleted row.
	if _, err := conn.ExecContext(ctx, `PRAGMA secure_delete = ON; PRAGMA foreign_keys = OFF`); err != nil {
		return err
	}
	defer func() {
		_, restored := conn.ExecContext(context.WithoutCancel(ctx), `PRAGMA foreign_keys = ON`)
		err = errors.Join(err, restored)
	}()
	tx, err := conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback() }()
	id, err := chatID(ctx, tx, workspace, sessionID)
	if err != nil {
		return err
	}
	tables, err := contentTables(ctx, tx)
	if err != nil {
		return err
	}
	for table, column := range tables {
		if _, err := tx.ExecContext(ctx, `DELETE FROM `+quoted(table)+` WHERE `+quoted(column)+` = ?`, id); err != nil {
			return err
		}
	}
	if _, err := tx.ExecContext(ctx, last, id); err != nil {
		return err
	}
	if err := tx.Commit(); err != nil {
		return err
	}
	// When another muxon reads just now, the log is not emptied. SQLite does it later, and
	// the session is deleted anyway.
	_, _ = conn.ExecContext(ctx, `PRAGMA wal_checkpoint(TRUNCATE)`)
	return nil
}

// contentTables returns every table that has rows of a chat, and its column with the
// chat id. It reads the schema, because a newer muxon may have added tables. It fails
// when one refers to such a row but not to the chat, because its rows would stay behind.
func contentTables(ctx context.Context, tx *sql.Tx) (map[string]string, error) {
	rows, err := tx.QueryContext(ctx, `
		SELECT t.name, k."from", k."table" FROM sqlite_schema AS t, pragma_foreign_key_list(t.name) AS k
		WHERE t.type = 'table'`)
	if err != nil {
		return nil, fmt.Errorf("read the schema: %w", err)
	}
	defer func() { _ = rows.Close() }()
	tables, others := map[string]string{}, map[string]string{}
	for rows.Next() {
		var table, column, parent string
		if err := rows.Scan(&table, &column, &parent); err != nil {
			return nil, fmt.Errorf("read the schema: %w", err)
		}
		if parent == "chats" {
			tables[table] = column
		} else {
			others[table] = parent
		}
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read the schema: %w", err)
	}
	for table, parent := range others {
		if tables[table] == "" && tables[parent] != "" {
			return nil, fmt.Errorf("the table %s of a newer muxon also has data of the session; update muxon first", table)
		}
	}
	return tables, nil
}

func quoted(name string) string { return `"` + strings.ReplaceAll(name, `"`, `""`) + `"` }

// ChatID returns the chat id of a session, also after [DB.Empty]. It returns
// [ErrNoSession] when the session is not stored.
func (d *DB) ChatID(ctx context.Context, workspace, sessionID string) (string, error) {
	return chatID(ctx, d.sql, workspace, sessionID)
}

// chatID also finds a session whose folder was replaced by a link since it was stored.
func chatID(ctx context.Context, q rowQuerier, workspace, sessionID string) (string, error) {
	var id string
	err := q.QueryRowContext(ctx, `SELECT id FROM chats WHERE session_id = ? AND workspace IN (?, ?) ORDER BY workspace = ? DESC LIMIT 1`,
		sessionID, workspace, canonicalPath(workspace), workspace).Scan(&id)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: %s in %s", ErrNoSession, sessionID, workspace)
	}
	if err != nil {
		return "", fmt.Errorf("find chat: %w", err)
	}
	return id, nil
}

// CheckChat returns [ErrNoSession] when the chat with that id was deleted.
func (d *DB) CheckChat(chatID string) error { return checkChat(d.sql, chatID) }

func checkChat(q rowQuerier, chatID string) error {
	var found int
	err := q.QueryRow(`SELECT COUNT(*) FROM chats WHERE id = ? AND outcome IS NOT ?`, chatID, DeletedOutcome).Scan(&found)
	if err != nil {
		return fmt.Errorf("find chat: %w", err)
	}
	if found == 0 {
		return ErrNoSession
	}
	return nil
}
