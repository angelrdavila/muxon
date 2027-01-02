package db

import (
	"context"
	"database/sql"
	"fmt"
)

// AddChatFolder stores a folder that muxon made for a session without a project. Parent is the
// one that all such folders are in, and [DB.Sessions] lists their sessions for it.
func (d *DB) AddChatFolder(ctx context.Context, folder, parent string) error {
	if _, err := d.sql.ExecContext(ctx, `INSERT INTO chat_folders (folder, parent, created_at) VALUES (?, ?, ?)`,
		canonicalPath(folder), canonicalPath(parent), now()); err != nil {
		return fmt.Errorf("save the folder %s: %w", folder, err)
	}
	return nil
}

// IsChatFolder reports whether [DB.AddChatFolder] stored exactly this path, without links.
func (d *DB) IsChatFolder(ctx context.Context, folder string) (bool, error) {
	var n int
	if err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM chat_folders WHERE folder = ?`, folder).Scan(&n); err != nil {
		return false, fmt.Errorf("find the folder %s: %w", folder, err)
	}
	return n > 0, nil
}

// UnusedChatFolders returns the folders below parent in which no session was ever saved.
func (d *DB) UnusedChatFolders(ctx context.Context, parent string) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT folder FROM chat_folders WHERE parent = ? AND folder NOT IN (SELECT workspace FROM chats) ORDER BY folder`, canonicalPath(parent))
	if err != nil {
		return nil, fmt.Errorf("find unused folders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var folder string
		if err := rows.Scan(&folder); err != nil {
			return nil, fmt.Errorf("find unused folders: %w", err)
		}
		out = append(out, folder)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find unused folders: %w", err)
	}
	return out, nil
}

// RemoveChatFolder forgets a folder from [DB.AddChatFolder] and the documents in it.
func (d *DB) RemoveChatFolder(ctx context.Context, folder string) error {
	at := canonicalPath(folder)
	return d.tx(func(tx *sql.Tx) error {
		for _, statement := range []string{
			`DELETE FROM documents WHERE project = ?`,
			`DELETE FROM document_folders WHERE project = ?`,
			`DELETE FROM document_projects WHERE project = ?`,
			`DELETE FROM mockup_copies WHERE workspace = ?`,
			`DELETE FROM chat_folders WHERE folder = ?`,
		} {
			if _, err := tx.ExecContext(ctx, statement, at); err != nil {
				return fmt.Errorf("forget the folder %s: %w", folder, err)
			}
		}
		return nil
	})
}
