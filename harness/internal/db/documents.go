package db

import (
	"context"
	"crypto/rand"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
)

// ErrNoDocument means that no document has that id.
var ErrNoDocument = errors.New("no such document is saved")

// ProjectPath returns a folder as [Document.Project] names it, with its links resolved.
func ProjectPath(folder string) string { return canonicalPath(folder) }

// Document is a file that a project keeps for the user. All sessions of the project share it.
type Document struct {
	ID string
	// Project is the folder of the project.
	Project string
	// Path is the file, relative to the folder that a session works in, with slashes.
	Path string
	// Workspace is the folder of the session that showed the file last: the project or one of
	// its worktrees.
	Workspace string
	// Title is the name that the user gave it, or empty.
	Title string
	// Folder is the one that the user put it in, or empty. It exists only here, not on disk.
	Folder string
	// SessionID is the session that showed it last. It is empty if the user added it.
	SessionID string
	Updated   time.Time
}

const documentColumns = `id, project, path, workspace, title, folder, session_id, updated_at`

// KeepDocument stores a document, or updates where and when it was shown last. It keeps the
// title and the folder that the user chose. It returns the id.
func (d *DB) KeepDocument(ctx context.Context, doc Document) (string, error) {
	var id string
	at := doc.Updated.UTC().Format(time.RFC3339Nano)
	if doc.Updated.IsZero() {
		at = now()
	}
	err := d.sql.QueryRowContext(ctx, `
		INSERT INTO documents (id, project, path, workspace, title, folder, session_id, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
		ON CONFLICT (project, path) DO UPDATE SET
			workspace = excluded.workspace, session_id = excluded.session_id, updated_at = excluded.updated_at
		RETURNING id`,
		rand.Text(), canonicalPath(doc.Project), doc.Path, canonicalPath(doc.Workspace), doc.Title, doc.Folder, doc.SessionID, at, at).Scan(&id)
	if err != nil {
		return "", fmt.Errorf("save the document %s: %w", doc.Path, err)
	}
	return id, nil
}

// Documents returns the documents of a project, or of every project if project is empty. The
// one that was shown last comes first.
func (d *DB) Documents(ctx context.Context, project string) ([]Document, error) {
	if project == "" {
		return d.documents(ctx, `1`)
	}
	return d.documents(ctx, `project = ?`, canonicalPath(project))
}

// Document returns the document with that id, or [ErrNoDocument].
func (d *DB) Document(ctx context.Context, id string) (Document, error) {
	found, err := d.documents(ctx, `id = ?`, id)
	if err != nil {
		return Document{}, err
	}
	if len(found) == 0 {
		return Document{}, ErrNoDocument
	}
	return found[0], nil
}

func (d *DB) documents(ctx context.Context, condition string, values ...any) ([]Document, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT `+documentColumns+` FROM documents WHERE `+condition+` ORDER BY rtrim(updated_at, 'Z') DESC, path`, values...) //nolint:gosec // G202: the condition is a constant of this package
	if err != nil {
		return nil, fmt.Errorf("find documents: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []Document
	for rows.Next() {
		var doc Document
		var updated string
		if err := rows.Scan(&doc.ID, &doc.Project, &doc.Path, &doc.Workspace, &doc.Title, &doc.Folder, &doc.SessionID, &updated); err != nil {
			return nil, fmt.Errorf("find documents: %w", err)
		}
		doc.Updated, _ = time.Parse(time.RFC3339Nano, updated)
		out = append(out, doc)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find documents: %w", err)
	}
	return out, nil
}

// RenameDocument gives a document a name of its own, or none if title is empty.
func (d *DB) RenameDocument(ctx context.Context, id, title string) error {
	return d.changeDocument(ctx, id, `UPDATE documents SET title = ? WHERE id = ?`, title, id)
}

// MoveDocument puts a document into a folder of its project, or into none if folder is empty.
// The folder is made if it is new.
func (d *DB) MoveDocument(ctx context.Context, id, folder string) error {
	return d.tx(func(tx *sql.Tx) error {
		if folder != "" {
			if _, err := tx.ExecContext(ctx, `
				INSERT INTO document_folders (project, name, created_at) SELECT project, ?, ? FROM documents WHERE id = ?
				ON CONFLICT DO NOTHING`, folder, now(), id); err != nil {
				return fmt.Errorf("make the folder %s: %w", folder, err)
			}
		}
		done, err := tx.ExecContext(ctx, `UPDATE documents SET folder = ? WHERE id = ?`, folder, id)
		return changedOne(done, err)
	})
}

// RemoveDocument forgets a document. Its file stays.
func (d *DB) RemoveDocument(ctx context.Context, id string) error {
	return d.changeDocument(ctx, id, `DELETE FROM documents WHERE id = ?`, id)
}

// RemoveDocumentsBelow forgets the documents of a project whose files are in a folder on disk,
// which is relative like [Document.Path].
func (d *DB) RemoveDocumentsBelow(ctx context.Context, project, dir string) error {
	dir = strings.TrimSuffix(dir, "/") + "/"
	_, err := d.sql.ExecContext(ctx, `DELETE FROM documents WHERE project = ? AND substr(path, 1, length(?)) = ?`, canonicalPath(project), dir, dir)
	if err != nil {
		return fmt.Errorf("remove documents: %w", err)
	}
	return nil
}

func (d *DB) changeDocument(ctx context.Context, id, query string, values ...any) error {
	done, err := d.sql.ExecContext(ctx, query, values...)
	if err := changedOne(done, err); err != nil {
		return fmt.Errorf("document %s: %w", id, err)
	}
	return nil
}

func changedOne(done sql.Result, err error) error {
	if err != nil {
		return err
	}
	if n, err := done.RowsAffected(); err != nil || n > 0 {
		return err
	}
	return ErrNoDocument
}

// DocumentFolders returns the folders of the documents of a project, by their names.
func (d *DB) DocumentFolders(ctx context.Context, project string) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx, `SELECT name FROM document_folders WHERE project = ? ORDER BY name COLLATE NOCASE, name`, canonicalPath(project))
	if err != nil {
		return nil, fmt.Errorf("find folders: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, fmt.Errorf("find folders: %w", err)
		}
		out = append(out, name)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find folders: %w", err)
	}
	return out, nil
}

// AddDocumentFolder makes a folder in a project. One that is there stays as it is.
func (d *DB) AddDocumentFolder(ctx context.Context, project, name string) error {
	_, err := d.sql.ExecContext(ctx, `INSERT INTO document_folders (project, name, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`,
		canonicalPath(project), name, now())
	if err != nil {
		return fmt.Errorf("make the folder %s: %w", name, err)
	}
	return nil
}

// RenameDocumentFolder renames a folder. If the new name is taken, the two become one.
func (d *DB) RenameDocumentFolder(ctx context.Context, project, from, to string) error {
	if from == to {
		return nil
	}
	return d.replaceFolder(ctx, project, from, to)
}

// RemoveDocumentFolder removes a folder. The documents in it stay in the project.
func (d *DB) RemoveDocumentFolder(ctx context.Context, project, name string) error {
	return d.replaceFolder(ctx, project, name, "")
}

func (d *DB) replaceFolder(ctx context.Context, project, from, to string) error {
	at := canonicalPath(project)
	return d.tx(func(tx *sql.Tx) error {
		if to != "" {
			if _, err := tx.ExecContext(ctx, `INSERT INTO document_folders (project, name, created_at) VALUES (?, ?, ?) ON CONFLICT DO NOTHING`, at, to, now()); err != nil {
				return fmt.Errorf("make the folder %s: %w", to, err)
			}
		}
		if _, err := tx.ExecContext(ctx, `UPDATE documents SET folder = ? WHERE project = ? AND folder = ?`, to, at, from); err != nil {
			return fmt.Errorf("move the documents of %s: %w", from, err)
		}
		if _, err := tx.ExecContext(ctx, `DELETE FROM document_folders WHERE project = ? AND name = ?`, at, from); err != nil {
			return fmt.Errorf("remove the folder %s: %w", from, err)
		}
		return nil
	})
}

// ShownFile is a file that a model showed in a session.
type ShownFile struct {
	Workspace, SessionID, Path string
	At                         time.Time
}

// ShownBefore returns the files that were shown in the sessions of a project before documents
// were stored, the oldest first. After [DB.SetImported] it returns none.
func (d *DB) ShownBefore(ctx context.Context, project string) ([]ShownFile, error) {
	at := canonicalPath(project)
	rows, err := d.sql.QueryContext(ctx, `
		SELECT c.workspace, c.session_id, json_extract(t.arguments_json, '$.path'), t.created_at
		FROM chats c JOIN tool_calls t ON t.chat_id = c.id
		WHERE `+ofProject+` AND t.name = 'preview' AND t.ok = 1
			AND json_type(t.arguments_json, '$.path') = 'text'
			AND NOT EXISTS (SELECT 1 FROM document_projects WHERE project = ?)
		ORDER BY t.id`, at, at, at, at)
	if err != nil {
		return nil, fmt.Errorf("find shown files: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []ShownFile
	for rows.Next() {
		var f ShownFile
		var created string
		if err := rows.Scan(&f.Workspace, &f.SessionID, &f.Path, &created); err != nil {
			return nil, fmt.Errorf("find shown files: %w", err)
		}
		f.At, _ = time.Parse(time.RFC3339Nano, created)
		out = append(out, f)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find shown files: %w", err)
	}
	return out, nil
}

// NotImported returns the projects that have sessions, and for which [DB.SetImported] was not
// called yet.
func (d *DB) NotImported(ctx context.Context) ([]string, error) {
	rows, err := d.sql.QueryContext(ctx, `
		SELECT DISTINCT COALESCE(w.project, c.workspace) AS project FROM chats c LEFT JOIN worktrees w ON w.folder = c.workspace
		WHERE NOT EXISTS (SELECT 1 FROM document_projects p WHERE p.project = COALESCE(w.project, c.workspace)) ORDER BY project`)
	if err != nil {
		return nil, fmt.Errorf("find projects: %w", err)
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var project string
		if err := rows.Scan(&project); err != nil {
			return nil, fmt.Errorf("find projects: %w", err)
		}
		out = append(out, project)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("find projects: %w", err)
	}
	return out, nil
}

// Imported reports whether [DB.SetImported] was called for the project.
func (d *DB) Imported(ctx context.Context, project string) (bool, error) {
	var n int
	err := d.sql.QueryRowContext(ctx, `SELECT COUNT(*) FROM document_projects WHERE project = ?`, canonicalPath(project)).Scan(&n)
	if err != nil {
		return false, fmt.Errorf("find the documents of %s: %w", project, err)
	}
	return n > 0, nil
}

// SetImported records that the files that were shown before are documents now.
func (d *DB) SetImported(ctx context.Context, project string) error {
	_, err := d.sql.ExecContext(ctx, `INSERT INTO document_projects (project, imported_at) VALUES (?, ?) ON CONFLICT DO NOTHING`, canonicalPath(project), now())
	if err != nil {
		return fmt.Errorf("save the documents of %s: %w", project, err)
	}
	return nil
}

// MockupCopy returns the digest of a mock-up as it was when the copy in a workspace and the
// one of the project were last the same. It is empty if they never were.
func (d *DB) MockupCopy(ctx context.Context, workspace, name string) (string, error) {
	var digest string
	err := d.sql.QueryRowContext(ctx, `SELECT digest FROM mockup_copies WHERE workspace = ? AND name = ?`, canonicalPath(workspace), name).Scan(&digest)
	if err != nil && !errors.Is(err, sql.ErrNoRows) {
		return "", fmt.Errorf("find the mock-up %s: %w", name, err)
	}
	return digest, nil
}

// SetMockupCopy stores the digest for [DB.MockupCopy], or removes it if it is empty.
func (d *DB) SetMockupCopy(ctx context.Context, workspace, name, digest string) error {
	at := canonicalPath(workspace)
	query, values := `INSERT INTO mockup_copies (workspace, name, digest) VALUES (?, ?, ?) ON CONFLICT DO UPDATE SET digest = excluded.digest`, []any{at, name, digest}
	if digest == "" {
		query, values = `DELETE FROM mockup_copies WHERE workspace = ? AND name = ?`, values[:2]
	}
	if _, err := d.sql.ExecContext(ctx, query, values...); err != nil {
		return fmt.Errorf("save the mock-up %s: %w", name, err)
	}
	return nil
}

// ForgetMockupCopies removes every digest of a workspace that [DB.SetMockupCopy] stored.
func (d *DB) ForgetMockupCopies(ctx context.Context, workspace string) error {
	if _, err := d.sql.ExecContext(ctx, `DELETE FROM mockup_copies WHERE workspace = ?`, canonicalPath(workspace)); err != nil {
		return fmt.Errorf("forget the mock-ups of %s: %w", workspace, err)
	}
	return nil
}
