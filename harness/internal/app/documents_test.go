package app

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/preview"
)

// tree makes a folder that counts as a worktree of the project.
func tree(t *testing.T, project string) string {
	t.Helper()
	folder := db.ProjectPath(t.TempDir())
	err := withDocuments(func(d *db.DB) error {
		return d.AddWorktree(t.Context(), db.Worktree{Folder: folder, Root: folder, Project: project, Branch: "b", Commit: "c"})
	})
	if err != nil {
		t.Fatal(err)
	}
	return folder
}

// content returns the text of a file, or "-" if there is none.
func content(t *testing.T, root, name string) string {
	t.Helper()
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(name)))
	if errors.Is(err, os.ErrNotExist) {
		return "-"
	}
	if err != nil {
		t.Fatal(err)
	}
	return string(text)
}

func wantContent(t *testing.T, root, name, want string) {
	t.Helper()
	if got := content(t, root, name); got != want {
		t.Errorf("%s in %s = %q, want %q", name, filepath.Base(root), got, want)
	}
}

func share(t *testing.T, project string, workspaces ...string) {
	t.Helper()
	for _, workspace := range workspaces {
		if err := syncMockups(t.Context(), project, workspace); err != nil {
			t.Fatal(err)
		}
	}
}

// documents returns the names of the documents of a project, or of all.
func documents(t *testing.T, project string) []string {
	t.Helper()
	list, err := Documents(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, d := range list.Documents {
		name := d.Name()
		if d.Missing() {
			name += " (missing)"
		}
		names = append(names, name)
	}
	slices.Sort(names)
	return names
}

func document(t *testing.T, project, name string) Document {
	t.Helper()
	list, err := Documents(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range list.Documents {
		if d.Name() == name {
			return d
		}
	}
	t.Fatalf("no document %q", name)
	return Document{}
}

func TestSessionsOfAProjectShareMockups(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	one, two := tree(t, project), tree(t, project)
	put(t, one, zorpPage, "first")
	put(t, one, zorpStyle, "style")
	share(t, project, one, two, project)
	for _, root := range []string{two, project} {
		wantContent(t, root, zorpPage, "first")
		wantContent(t, root, zorpStyle, "style")
	}
	if got := documents(t, project); !slices.Equal(got, []string{"zorp"}) {
		t.Errorf("documents = %q", got)
	}

	put(t, two, zorpPage, "second")
	if err := os.Remove(filepath.Join(two, filepath.FromSlash(zorpStyle))); err != nil {
		t.Fatal(err)
	}
	share(t, project, two, one)
	wantContent(t, one, zorpPage, "second")
	wantContent(t, one, zorpStyle, "-")

	if err := os.RemoveAll(filepath.Join(one, filepath.FromSlash(mockup.Dir), "zorp")); err != nil {
		t.Fatal(err)
	}
	share(t, project, one, two)
	wantContent(t, two, zorpPage, "-")
	if got := documents(t, project); len(got) > 0 {
		t.Errorf("documents after the mock-up was deleted = %q", got)
	}
}

func TestBothVersionsOfAMockupStay(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	one, two := tree(t, project), tree(t, project)
	put(t, one, zorpPage, "first")
	share(t, project, one, two)
	put(t, one, zorpPage, "from one")
	put(t, two, zorpPage, "from two")
	share(t, project, one, two, one)
	for _, root := range []string{one, two} {
		wantContent(t, root, zorpPage, "from two")
		wantContent(t, root, ".muxon/mockups/zorp-2/index.html", "from one")
	}
	share(t, project, one, two, one)
	if got := documents(t, project); !slices.Equal(got, []string{"zorp", "zorp-2"}) {
		t.Errorf("documents = %q", got)
	}
}

func TestAChangeWinsOverADeletion(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	one, two := tree(t, project), tree(t, project)
	put(t, one, zorpPage, "first")
	share(t, project, one, two)
	put(t, one, zorpPage, "changed")
	if err := os.RemoveAll(filepath.Join(two, filepath.FromSlash(mockup.Dir), "zorp")); err != nil {
		t.Fatal(err)
	}
	share(t, project, one, two)
	wantContent(t, two, zorpPage, "changed")
}

func TestLostFoldersDeleteNothing(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	one, two := tree(t, project), tree(t, project)
	put(t, one, zorpPage, "first")
	share(t, project, one, two)

	if err := os.RemoveAll(filepath.Join(one, ".muxon")); err != nil {
		t.Fatal(err)
	}
	share(t, project, one)
	wantContent(t, one, zorpPage, "first")

	l, err := libraryOf(project)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.RemoveAll(l.root); err != nil {
		t.Fatal(err)
	}
	put(t, one, otherPage, "only in one")
	share(t, project, two, one, two)
	for _, root := range []string{one, two} {
		wantContent(t, root, zorpPage, "first")
		wantContent(t, root, otherPage, "only in one")
	}

	// The model makes a new mock-up after all were lost, and before the next goal.
	if err := os.RemoveAll(filepath.Join(one, ".muxon")); err != nil {
		t.Fatal(err)
	}
	put(t, one, ".muxon/mockups/new/index.html", "new")
	put(t, one, mockup.IgnoreFile, "*\n")
	if err := KeepShown(t.Context(), project, one, "s", ".muxon/mockups/new/index.html"); err != nil {
		t.Fatal(err)
	}
	share(t, project, one)
	wantContent(t, one, zorpPage, "first")
	if got := documents(t, project); !slices.Equal(got, []string{"new", "other", "zorp"}) {
		t.Errorf("documents = %q", got)
	}
}

func TestDocumentsFromBeforeAreFound(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project, other := db.ProjectPath(t.TempDir()), db.ProjectPath(t.TempDir())
	work := tree(t, project)
	put(t, project, zorpPage, "project")
	put(t, work, otherPage, "worktree")
	put(t, work, "docs/quux.md", "# Quux")
	put(t, other, "plan.zorp", "\x00\x01")
	call := func(workspace, path string) {
		t.Helper()
		err := withDocuments(func(d *db.DB) error {
			chat, err := d.StartChat(db.Chat{Workspace: workspace, SessionID: filepath.Base(workspace)})
			if err != nil {
				return err
			}
			args, _ := json.Marshal(map[string]string{"path": path})
			return d.RecordTool(chat, db.ToolCall{Name: "preview", Arguments: args, OK: true})
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	call(work, "docs/quux.md")
	call(work, "docs/gone.md")
	call(other, "plan.zorp")

	if got := documents(t, project); !slices.Equal(got, []string{"other", "quux.md", "zorp"}) {
		t.Errorf("documents of the project = %q", got)
	}
	if got := documents(t, ""); !slices.Equal(got, []string{"other", "plan.zorp", "quux.md", "zorp"}) {
		t.Errorf("all documents = %q", got)
	}
	wantContent(t, project, otherPage, "-")
	if err := RemoveDocument(t.Context(), document(t, project, "quux.md").ID); err != nil {
		t.Fatal(err)
	}
	if got := documents(t, project); slices.Contains(got, "quux.md") {
		t.Errorf("a removed document came back: %q", got)
	}
	wantContent(t, work, "docs/quux.md", "# Quux")
}

func TestTheNewerFileIsTheDocument(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	work := tree(t, project)
	put(t, project, "plan.md", "old")
	past := time.Now().Add(-time.Hour)
	if err := os.Chtimes(filepath.Join(project, "plan.md"), past, past); err != nil {
		t.Fatal(err)
	}
	put(t, work, "plan.md", "new")
	if err := KeepShown(t.Context(), project, work, "s", "plan.md"); err != nil {
		t.Fatal(err)
	}
	at := func(want string) {
		t.Helper()
		if got := document(t, project, "plan.md"); filepath.Dir(got.File) != want || got.Kind != preview.Markdown {
			t.Errorf("the document is %s (%s), want it in %s", got.File, got.Kind, want)
		}
	}
	at(work)
	future := time.Now().Add(time.Hour)
	if err := os.Chtimes(filepath.Join(project, "plan.md"), future, future); err != nil {
		t.Fatal(err)
	}
	at(project)
	if err := errors.Join(os.Remove(filepath.Join(work, "plan.md")), os.Remove(filepath.Join(project, "plan.md"))); err != nil {
		t.Fatal(err)
	}
	if got := documents(t, project); !slices.Equal(got, []string{"plan.md (missing)"}) {
		t.Errorf("documents = %q", got)
	}
}

func TestAddDocument(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	work := tree(t, project)
	put(t, project, "docs/a.zorp", "\x00\x01")
	put(t, work, "b.md", "b")
	put(t, project, ".env", "KEY=secret")
	for _, file := range []string{"docs/a.zorp", filepath.Join(work, "b.md")} {
		if _, err := AddDocument(t.Context(), project, file); err != nil {
			t.Errorf("AddDocument(%q): %v", file, err)
		}
	}
	if got := documents(t, project); !slices.Equal(got, []string{"a.zorp", "b.md"}) {
		t.Errorf("documents = %q", got)
	}
	outside := t.TempDir()
	put(t, outside, "c.md", "c")
	if _, err := AddDocument(t.Context(), project, filepath.Join(outside, "c.md")); !errors.Is(err, ErrOutsideProject) {
		t.Errorf("a file outside the project: %v", err)
	}
	for _, file := range []string{"gone.md", ".env", "docs"} {
		if _, err := AddDocument(t.Context(), project, file); err == nil {
			t.Errorf("AddDocument(%q) works", file)
		}
	}
}

func TestOrganizeDocuments(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	for _, name := range []string{"a.md", "b.md", "c.md"} {
		put(t, project, name, name)
		if _, err := AddDocument(t.Context(), project, name); err != nil {
			t.Fatal(err)
		}
	}
	id := document(t, project, "a.md").ID
	if err := errors.Join(
		RenameDocument(t.Context(), id, "  The\n zorp plan "),
		MoveDocument(t.Context(), id, "plans"),
		AddDocumentFolder(t.Context(), project, "Empty"),
	); err != nil {
		t.Fatal(err)
	}
	for name, err := range map[string]error{
		"a long name": RenameDocument(t.Context(), id, strings.Repeat("a", maxDocumentName+1)), "a folder without a name": AddDocumentFolder(t.Context(), project, " "),
		"a new name that is empty": RenameDocumentFolder(t.Context(), project, "plans", ""),
	} {
		if err == nil {
			t.Errorf("%s works", name)
		}
	}
	list, err := Documents(t.Context(), project)
	if err != nil {
		t.Fatal(err)
	}
	shape := func(l DocumentList) string {
		var out []string
		for _, g := range l.Groups() {
			var names []string
			for _, d := range g.Documents {
				names = append(names, d.Name())
			}
			slices.Sort(names)
			out = append(out, g.Folder+"["+strings.Join(names, " ")+"]")
		}
		return strings.Join(out, " ")
	}
	if got, want := shape(list), "Empty[] plans[The zorp plan] [b.md c.md]"; got != want {
		t.Errorf("groups = %s, want %s", got, want)
	}
	if got, want := shape(list.Search("ZORP plans")), "plans[The zorp plan]"; got != want {
		t.Errorf("found %s, want %s", got, want)
	}
	if got := shape(list.Search("quux")); got != "" {
		t.Errorf("found %s, want nothing", got)
	}
	wantContent(t, project, "a.md", "a.md")
}

func TestOpenDocuments(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	one, two := tree(t, project), tree(t, project)
	put(t, one, zorpPage, "<title>zorp</title>")
	put(t, one, "plan.md", "# The plan")
	share(t, project, one)
	if err := KeepShown(t.Context(), project, one, "s", "plan.md"); err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{"zorp": document(t, project, "zorp").ID, "plan.md": document(t, project, "plan.md").ID}
	texts := map[string]string{"zorp": "<title>zorp</title>", "plan.md": "The plan"}

	session := NewSession(SessionOptions{Workspace: two, Worktree: &Worktree{Project: project, Folder: two}})
	var outside DocumentViewer
	for what, open := range map[string]func(context.Context, string) (PreviewOpened, error){"session": session.OpenDocument, "outside": outside.OpenDocument} {
		for name, id := range ids {
			page, err := open(t.Context(), id)
			if err != nil {
				t.Errorf("%s: open %s: %v", what, name, err)
				continue
			}
			text, err := get(t, page.URL+"files/"+path.Base(page.Path))
			if err != nil || !strings.Contains(text, texts[name]) {
				t.Errorf("%s: %s is shown as %q, %v", what, name, text, err)
			}
		}
		if _, err := open(t.Context(), "nothing"); !errors.Is(err, db.ErrNoDocument) {
			t.Errorf("%s: a document that is gone: %v", what, err)
		}
	}
	wantContent(t, two, zorpPage, "-")
	session.syncMockups(t.Context())
	if got := session.pages.currentMockup(); got != zorpPage {
		t.Errorf("the next goal is about %q, want the opened mock-up", got)
	}
	page, err := session.OpenDocument(t.Context(), ids["zorp"])
	if err != nil || !strings.HasPrefix(page.File, two) {
		t.Errorf("the session opens %s, %v, want its own copy", page.File, err)
	}
	session.Close()
	if err := outside.Close(); err != nil {
		t.Error(err)
	}
	if _, err := get(t, page.URL); err == nil {
		t.Error("the page is still there after the session")
	}
}

func TestRemoveMockup(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	one := tree(t, project)
	put(t, one, zorpPage, "zorp")
	share(t, project, one)
	if err := RemoveDocument(t.Context(), document(t, project, "zorp").ID); err != nil {
		t.Fatal(err)
	}
	if got := documents(t, project); len(got) > 0 {
		t.Errorf("documents = %q", got)
	}
	share(t, project, one)
	wantContent(t, one, zorpPage, "-")
	l, err := libraryOf(project)
	if err != nil {
		t.Fatal(err)
	}
	removed := filepath.Join(l.root, "removed")
	entries, err := os.ReadDir(removed)
	if err != nil || len(entries) != 1 {
		t.Fatalf("removed mock-ups = %v, %v", entries, err)
	}
	wantContent(t, removed, entries[0].Name()+"/index.html", "zorp")
	old := filepath.Join(removed, time.Now().Add(-keepRemoved-time.Hour).UTC().Format(removedTime)+"-zorp")
	if err := errors.Join(os.Rename(filepath.Join(removed, entries[0].Name()), old), os.Mkdir(filepath.Join(removed, "quux"), 0o755)); err != nil {
		t.Fatal(err)
	}
	l.clean(removed)
	if entries, err := os.ReadDir(removed); err != nil || len(entries) != 1 || entries[0].Name() != "quux" {
		t.Errorf("after 30 days = %v, %v", entries, err)
	}
}

func TestOpenNearADocument(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := db.ProjectPath(t.TempDir())
	put(t, project, "docs/plan.md", "# The plan")
	put(t, project, "docs/more.zorp", "\x00")
	put(t, project, zorpPage, "zorp")
	put(t, project, "quux.md", "# Quux")
	plan, err := AddDocument(t.Context(), project, "docs/plan.md")
	if err != nil {
		t.Fatal(err)
	}
	session := NewSession(SessionOptions{Workspace: project})
	defer session.Close()
	var outside DocumentViewer
	defer outside.Close()
	type opener interface {
		OpenDocument(context.Context, string) (PreviewOpened, error)
		OpenNear(PreviewOpened, string) (PreviewOpened, error)
	}
	for what, open := range map[string]opener{"session": session, "outside": &outside} {
		page, err := open.OpenDocument(t.Context(), plan.ID)
		if err != nil || page.Root() != project {
			t.Fatalf("%s: %s is in %s, %v", what, page.File, page.Root(), err)
		}
		if near, err := open.OpenNear(page, "docs/more.zorp"); err != nil || near.Kind != DocumentOther || near.Root() != project {
			t.Errorf("%s: the other file is %+v, %v", what, near, err)
		}
		if _, err := open.OpenNear(page, "../out.md"); err == nil {
			t.Errorf("%s: a file outside the project was opened", what)
		}
		quux, err := open.OpenNear(page, "quux.md")
		if err != nil || plan.ShownAs(quux, project) {
			t.Errorf("%s: another file counts as the document: %v", what, err)
		}
		for _, folder := range []string{"", project, filepath.ToSlash(project), project + string(filepath.Separator)} {
			if !plan.ShownAs(page, folder) {
				t.Errorf("%s: the page does not show its document in the list of %q", what, folder)
			}
		}
	}

	page, err := session.OpenPreview("docs/plan.md")
	if err != nil || !session.InWorkspace(page) {
		t.Errorf("the page of the session is elsewhere, %v", err)
	}
	if _, err := session.OpenNear(page, zorpPage); err != nil || session.pages.currentMockup() != zorpPage {
		t.Errorf("the next goal is about %q, %v", session.pages.currentMockup(), err)
	}
	copied := PreviewOpened{Path: plan.Path, File: filepath.Join(t.TempDir(), "docs", "plan.md")}
	if !plan.ShownAs(copied, filepath.ToSlash(project)) || plan.ShownAs(copied, "") || plan.ShownAs(PreviewOpened{}, project) {
		t.Error("the copy in a worktree is not the document of the project, or is that of any project")
	}
}
