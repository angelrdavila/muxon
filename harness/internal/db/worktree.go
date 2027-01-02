package db

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
)

// ErrNoWorktree means that muxon made no worktree with that folder.
var ErrNoWorktree = errors.New("the folder is not a worktree of muxon")

// Worktree is a git worktree that muxon made for a session. The folder is the workspace of
// the session.
type Worktree struct {
	Folder string
	// Root is the top folder of the worktree. Folder is below it if the project is a part of
	// a repository.
	Root string
	// Project is the folder of the project that lists the session.
	Project string
	Branch  string
	// Commit is where the branch started.
	Commit string
	// Trusted is set when trust in the project holds in the worktree too.
	Trusted bool
	// SetUp is set after [DB.SetWorktreeUp].
	SetUp bool
}

// AddWorktree stores a worktree.
func (d *DB) AddWorktree(ctx context.Context, w Worktree) error {
	_, err := d.sql.ExecContext(ctx, `
		INSERT INTO worktrees (folder, root, project, branch, commit_id, trusted, created_at) VALUES (?, ?, ?, ?, ?, ?, ?)`,
		canonicalPath(w.Folder), canonicalPath(w.Root), canonicalPath(w.Project), w.Branch, w.Commit, w.Trusted, now())
	if err != nil {
		return fmt.Errorf("save the worktree %s: %w", w.Folder, err)
	}
	return nil
}

// Worktree returns the worktree with that folder, or [ErrNoWorktree].
func (d *DB) Worktree(ctx context.Context, folder string) (Worktree, error) {
	found, err := d.worktrees(ctx, `folder = ?`, folder)
	if err == nil && len(found) == 0 {
		err = ErrNoWorktree
	}
	if err != nil {
		return Worktree{}, err
	}
	return found[0], nil
}

// Worktrees returns those of a project, the newest one first.
func (d *DB) Worktrees(ctx context.Context, project string) ([]Worktree, error) {
	return d.worktrees(ctx, `project = ?`, project)
}

func (d *DB) worktrees(ctx context.Context, condition, folder string) ([]Worktree, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT folder, root, project, branch, commit_id, trusted, setup_at IS NOT NULL
		FROM worktrees WHERE `+condition+` ORDER BY rtrim(created_at, 'Z') DESC`, canonicalPath(folder))
	if err != nil {
		return nil, fmt.Errorf("find worktrees: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Worktree
	for rows.Next() {
		var w Worktree
		if err := rows.Scan(&w.Folder, &w.Root, &w.Project, &w.Branch, &w.Commit, &w.Trusted, &w.SetUp); err != nil {
			return nil, fmt.Errorf("find worktrees: %w", err)
		}
		out = append(out, w)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find worktrees: %w", err)
	}
	return out, nil
}

// SetWorktreeUp records that the setup command of a worktree had its turn.
func (d *DB) SetWorktreeUp(ctx context.Context, folder string) error {
	if _, err := d.sql.ExecContext(ctx, `UPDATE worktrees SET setup_at = ? WHERE folder = ?`, now(), canonicalPath(folder)); err != nil {
		return fmt.Errorf("save the setup of the worktree %s: %w", folder, err)
	}
	return nil
}

// RemoveWorktree forgets a worktree. Its sessions are not listed under the project any more.
func (d *DB) RemoveWorktree(ctx context.Context, folder string) error {
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM worktrees WHERE folder = ?`, canonicalPath(folder)); err != nil {
		return fmt.Errorf("forget the worktree %s: %w", folder, err)
	}
	return nil
}

// SessionFolder returns the workspace of a session that [DB.Sessions] lists for a project: the
// project itself, one of its worktrees, or one from [DB.ChatFolders]. It returns [ErrNoSession] when there is none.
func (d *DB) SessionFolder(ctx context.Context, project, sessionID string) (string, error) {
	var folder string
	at := canonicalPath(project)
	err := d.sql.QueryRowContext(ctx, `SELECT workspace FROM chats WHERE session_id = ? AND `+ofProject+` ORDER BY workspace = ? DESC LIMIT 1`,
		sessionID, at, at, at, at).Scan(&folder)
	if errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("%w: %s in %s", ErrNoSession, sessionID, project)
	}
	if err != nil {
		return "", fmt.Errorf("find chat: %w", err)
	}
	return folder, nil
}
