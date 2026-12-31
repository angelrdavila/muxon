package db

import (
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"time"
)

func keep(t *testing.T, database *DB, doc Document) string {
	t.Helper()
	id, err := database.KeepDocument(t.Context(), doc)
	if err != nil {
		t.Fatal(err)
	}
	return id
}

func paths(t *testing.T, database *DB, project string) []string {
	t.Helper()
	docs, err := database.Documents(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, doc := range docs {
		out = append(out, doc.Path)
	}
	return out
}

func TestDocumentsBelongToTheProject(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project, other, tree := canonicalPath(t.TempDir()), canonicalPath(t.TempDir()), canonicalPath(t.TempDir())
	start := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	first := keep(t, database, Document{Project: project, Workspace: project, Path: "zorp.md", SessionID: "a", Updated: start})
	keep(t, database, Document{Project: project, Workspace: project, Path: "quux.pdf", SessionID: "a", Updated: start.Add(time.Hour)})
	keep(t, database, Document{Project: other, Workspace: other, Path: "zorp.md", Updated: start.Add(2 * time.Hour)})

	if err := database.RenameDocument(t.Context(), first, "The zorp"); err != nil {
		t.Fatal(err)
	}
	if err := database.MoveDocument(t.Context(), first, "Plans"); err != nil {
		t.Fatal(err)
	}
	again := keep(t, database, Document{Project: project, Workspace: tree, Path: "zorp.md", SessionID: "b", Updated: start.Add(3 * time.Hour)})
	if again != first {
		t.Errorf("shown again, the document is another one")
	}
	want := Document{ID: first, Project: project, Workspace: tree, Path: "zorp.md", Title: "The zorp", Folder: "Plans", SessionID: "b", Updated: start.Add(3 * time.Hour)}
	if got, err := database.Document(t.Context(), first); err != nil || got != want {
		t.Errorf("Document() = %+v, %v, want %+v", got, err, want)
	}
	if got := paths(t, database, project); !slices.Equal(got, []string{"zorp.md", "quux.pdf"}) {
		t.Errorf("documents of the project = %q", got)
	}
	if got := paths(t, database, ""); len(got) != 3 {
		t.Errorf("all documents = %q", got)
	}

	if err := database.RemoveDocument(t.Context(), first); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"Document":       func() error { _, err := database.Document(t.Context(), first); return err }(),
		"RenameDocument": database.RenameDocument(t.Context(), first, "x"),
		"MoveDocument":   database.MoveDocument(t.Context(), first, ""),
		"RemoveDocument": database.RemoveDocument(t.Context(), first),
	} {
		if !errors.Is(err, ErrNoDocument) {
			t.Errorf("%s() of a document that is gone = %v", name, err)
		}
	}
}

func TestDocumentFolders(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project, other := t.TempDir(), t.TempDir()
	one := keep(t, database, Document{Project: project, Workspace: project, Path: "one"})
	two := keep(t, database, Document{Project: project, Workspace: project, Path: "two"})
	folders := func(want ...string) {
		t.Helper()
		if got, err := database.DocumentFolders(t.Context(), project); err != nil || !slices.Equal(got, want) {
			t.Errorf("folders = %q, %v, want %q", got, err, want)
		}
	}
	in := func(id, want string) {
		t.Helper()
		if doc, err := database.Document(t.Context(), id); err != nil || doc.Folder != want {
			t.Errorf("%s is in %q, %v, want %q", doc.Path, doc.Folder, err, want)
		}
	}
	do := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	do(database.AddDocumentFolder(t.Context(), project, "zorps"))
	do(database.AddDocumentFolder(t.Context(), project, "zorps"))
	do(database.AddDocumentFolder(t.Context(), other, "elsewhere"))
	do(database.MoveDocument(t.Context(), one, "zorps"))
	do(database.MoveDocument(t.Context(), two, "Quux"))
	folders("Quux", "zorps")
	do(database.RenameDocumentFolder(t.Context(), project, "zorps", "zorps"))
	do(database.RenameDocumentFolder(t.Context(), project, "zorps", "Quux"))
	folders("Quux")
	in(one, "Quux")
	do(database.RemoveDocumentFolder(t.Context(), project, "Quux"))
	folders()
	in(one, "")
	in(two, "")
}

func TestRemoveDocumentsBelow(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project := t.TempDir()
	for _, path := range []string{"a_b/one", "a_b/c/two", "axb/three", "a_b"} {
		keep(t, database, Document{Project: project, Workspace: project, Path: path})
	}
	if err := database.RemoveDocumentsBelow(t.Context(), project, "a_b"); err != nil {
		t.Fatal(err)
	}
	got := paths(t, database, project)
	slices.Sort(got)
	if !slices.Equal(got, []string{"a_b", "axb/three"}) {
		t.Errorf("left are %q", got)
	}
}

func TestShownBefore(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	project, tree := canonicalPath(t.TempDir()), canonicalPath(t.TempDir())
	if err := database.AddWorktree(t.Context(), Worktree{Folder: tree, Root: tree, Project: project, Branch: "b", Commit: "c"}); err != nil {
		t.Fatal(err)
	}
	call := func(workspace, session, name, args string, ok bool) {
		t.Helper()
		if err := database.RecordTool(startChat(t, database, workspace, session), ToolCall{Name: name, Arguments: json.RawMessage(args), OK: ok}); err != nil {
			t.Fatal(err)
		}
	}
	call(project, "a", "preview", `{"path":"zorp.md"}`, true)
	call(project, "a", "preview", `{"path":"refused.md"}`, false)
	call(project, "a", "preview", `{"path":7}`, true)
	call(project, "a", "read", `{"path":"read.md"}`, true)
	call(tree, "b", "preview", `{"path":"quux.html"}`, true)
	call(t.TempDir(), "c", "preview", `{"path":"other.md"}`, true)

	shown := func() (got []string) {
		t.Helper()
		files, err := database.ShownBefore(t.Context(), project)
		if err != nil {
			t.Fatal(err)
		}
		for _, f := range files {
			got = append(got, f.SessionID+" "+f.Path)
			if f.At.IsZero() || f.Workspace == "" {
				t.Errorf("a shown file without a time or a folder: %+v", f)
			}
		}
		return got
	}
	if got := shown(); !slices.Equal(got, []string{"a zorp.md", "b quux.html"}) {
		t.Errorf("shown before = %q", got)
	}
	if projects, err := database.NotImported(t.Context()); err != nil || len(projects) != 2 || !slices.Contains(projects, project) {
		t.Errorf("NotImported() = %q, %v", projects, err)
	}
	for range 2 {
		if err := database.SetImported(t.Context(), project); err != nil {
			t.Fatal(err)
		}
	}
	if got := shown(); len(got) > 0 {
		t.Errorf("shown before, after the import = %q", got)
	}
	if projects, err := database.NotImported(t.Context()); err != nil || slices.Contains(projects, project) {
		t.Errorf("NotImported() after the import = %q, %v", projects, err)
	}
}

func TestMockupCopy(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	database := openTest(t)
	workspace := t.TempDir()
	for _, want := range []string{"", "one", "two", ""} {
		if err := database.SetMockupCopy(t.Context(), workspace, "zorp", want); err != nil {
			t.Fatal(err)
		}
		if got, err := database.MockupCopy(t.Context(), workspace, "zorp"); err != nil || got != want {
			t.Errorf("MockupCopy() = %q, %v, want %q", got, err, want)
		}
	}
	if err := errors.Join(database.SetMockupCopy(t.Context(), workspace, "zorp", "one"), database.ForgetMockupCopies(t.Context(), workspace)); err != nil {
		t.Fatal(err)
	}
	if got, err := database.MockupCopy(t.Context(), workspace, "zorp"); err != nil || got != "" {
		t.Errorf("a forgotten copy = %q, %v", got, err)
	}
}
