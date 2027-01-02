package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/export"
	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// DocumentKind is how a document can be shown.
type DocumentKind = preview.Kind

// The kinds of documents that an interface treats in a way of its own. The page of any other
// one shows what is in it.
const (
	DocumentHTML     = preview.HTML
	DocumentMarkdown = preview.Markdown
	DocumentWord     = preview.Word
	DocumentPDF      = preview.PDF
	DocumentPicture  = preview.Picture
	DocumentMedia    = preview.Media
	DocumentText     = preview.Text
	// DocumentOther is a file that muxon can't show.
	DocumentOther = preview.Other
)

// Document is a file that belongs to a project: one that a model showed, a mock-up, or one
// that the user added. All sessions of the project share it.
type Document struct {
	ID string
	// Project is the folder of the project.
	Project string
	// Path is the file, relative to the folder that a session works in, with slashes.
	Path string
	// Title is the name that the user gave it, or empty. See [Document.Name].
	Title string
	// Folder is the one that the user put it in, or empty. The file itself does not move.
	Folder string
	// Shown is when it was shown last, or added.
	Shown time.Time
	// File is where the file is now. It is empty if the file is missing, and then so is the
	// rest.
	File     string
	Kind     DocumentKind
	Size     int64
	Modified time.Time

	// root is the folder that Path is relative to, and workspace the one of the session that
	// showed the document last.
	root, workspace string
	// away is set if a folder where the file can be does not answer.
	away bool
}

// Name is what the user calls the document.
func (d Document) Name() string {
	if d.Title != "" {
		return d.Title
	}
	name := mockup.Name(d.Path)
	switch base := path.Base(d.Path); {
	case name == "" || name == base:
		return base
	case base == "index.html":
		return name
	default:
		return name + "/" + base
	}
}

// ShownAs reports whether page shows the document. The page of a session can show the copy in
// its own workspace, so in one project the path is enough. It does not touch the project.
func (d Document) ShownAs(page PreviewOpened, project string) bool {
	return page.File != "" && (d.File == page.File || project != "" && d.Path == page.Path && d.Project == reach.Resolved(project))
}

// Away reports whether muxon can't tell if the file is gone, because a folder where it can be
// does not answer.
func (d Document) Away() bool { return d.away && d.File == "" }

// Missing reports whether the file is gone, or can't be reached.
func (d Document) Missing() bool { return d.File == "" }

// IsMockup reports whether the document is a page of a mock-up. muxon keeps the files of
// those itself.
func (d Document) IsMockup() bool { return mockup.Named(d.Path) }

// What says in a word what the document is.
func (d Document) What() string {
	switch {
	case d.Away():
		return "Can't be reached now"
	case d.Missing():
		return "Missing"
	case d.IsMockup():
		return "Mock-up"
	}
	return map[DocumentKind]string{
		preview.HTML: "Page", preview.Markdown: "Markdown", preview.Word: "Word", preview.PDF: "PDF",
		preview.Picture: "Picture", preview.Media: "Media", preview.Text: "Text", preview.Other: "File",
	}[d.Kind]
}

// Describe says what the document is, where it is and when it was shown.
func (d Document) Describe(now time.Time) string {
	where := d.Path
	if d.IsMockup() && !d.Missing() {
		where = ""
	}
	return strings.Join(slices.DeleteFunc([]string{d.What(), where, Ago(d.Shown, now)}, func(part string) bool { return part == "" }), " · ")
}

// DocumentList are the documents of one project or of all.
type DocumentList struct {
	// Documents start with the one that was shown last.
	Documents []Document
	// Folders has the names of the folders of each project, also the empty ones.
	Folders map[string][]string
	// Chats has the titles of those Documents.Project that are chats without a project.
	Chats map[string]string
}

// ChatName names the folder of a chat without a project in a list. It is empty for a project.
func (l DocumentList) ChatName(folder string) string {
	if title := l.Chats[folder]; title != "" {
		return NoProject + " · " + title
	}
	return ""
}

// DocumentGroup is a part of a list that belongs together.
type DocumentGroup struct {
	Project string
	// Folder is empty for the documents that are in none.
	Folder    string
	Documents []Document
}

// Search returns the documents that have every word of text in their names, folders or
// projects.
func (l DocumentList) Search(text string) DocumentList {
	words := strings.Fields(strings.ToLower(text))
	if len(words) == 0 {
		return l
	}
	found := DocumentList{Chats: l.Chats}
	for _, d := range l.Documents {
		in := strings.ToLower(strings.Join([]string{d.Name(), d.Path, d.Folder, ProjectName(d.Project), l.Chats[d.Project]}, "\n"))
		if !slices.ContainsFunc(words, func(word string) bool { return !strings.Contains(in, word) }) {
			found.Documents = append(found.Documents, d)
		}
	}
	return found
}

// Find returns the one document that ref means: its id, its path, its name, or words that only
// it has.
func (l DocumentList) Find(ref string) (Document, error) {
	ref = strings.TrimSpace(ref)
	if ref == "" {
		return Document{}, errors.New("name a document")
	}
	for _, means := range []func(Document) bool{
		func(d Document) bool { return d.ID == ref },
		func(d Document) bool { return d.Path == path.Clean(filepath.ToSlash(ref)) },
		func(d Document) bool { return strings.EqualFold(d.Name(), ref) },
	} {
		if i := slices.IndexFunc(l.Documents, means); i >= 0 {
			rest := l.Documents[i+1:]
			if j := slices.IndexFunc(rest, means); j >= 0 {
				return Document{}, &AmbiguousError{Ref: ref, Documents: []Document{l.Documents[i], rest[j]}}
			}
			return l.Documents[i], nil
		}
	}
	switch found := l.Search(ref).Documents; len(found) {
	case 0:
		return Document{}, fmt.Errorf("no document has the name %q", ref)
	case 1:
		return found[0], nil
	default:
		return Document{}, &AmbiguousError{Ref: ref, Documents: found}
	}
}

// AmbiguousError means that more than one document fits.
type AmbiguousError struct {
	Ref       string
	Documents []Document
}

func (e *AmbiguousError) Error() string {
	var fit []string
	for _, d := range e.Documents[:min(len(e.Documents), 5)] {
		fit = append(fit, fmt.Sprintf("%s (%s in %s)", d.Name(), d.Path, ProjectName(d.Project)))
	}
	return fmt.Sprintf("%q can be more than one document, such as %s. Give the path or the id", e.Ref, strings.Join(fit, " and "))
}

// Groups sorts the documents into projects and folders. The project with the newest document
// comes first. In each, the folders come before the documents that are in none.
func (l DocumentList) Groups() []DocumentGroup {
	var projects []string
	in := map[[2]string][]Document{}
	folders := map[string][]string{}
	for project, names := range l.Folders {
		folders[project] = slices.Clone(names)
	}
	for _, d := range l.Documents {
		if !slices.Contains(projects, d.Project) {
			projects = append(projects, d.Project)
		}
		if d.Folder != "" && !slices.Contains(folders[d.Project], d.Folder) {
			folders[d.Project] = append(folders[d.Project], d.Folder)
		}
		at := [2]string{d.Project, d.Folder}
		in[at] = append(in[at], d)
	}
	for project := range folders {
		if !slices.Contains(projects, project) && len(folders[project]) > 0 {
			projects = append(projects, project)
		}
	}
	var out []DocumentGroup
	for _, project := range projects {
		slices.SortFunc(folders[project], func(a, b string) int {
			return cmp.Or(cmp.Compare(strings.ToLower(a), strings.ToLower(b)), cmp.Compare(a, b))
		})
		for _, folder := range append(folders[project], "") {
			docs := in[[2]string{project, folder}]
			if folder != "" || len(docs) > 0 {
				out = append(out, DocumentGroup{Project: project, Folder: folder, Documents: docs})
			}
		}
	}
	return out
}

// Documents lists the documents of a project, or of every project if project is empty.
func Documents(ctx context.Context, project string) (DocumentList, error) {
	database, err := db.OpenFor(project)
	if err != nil {
		return DocumentList{}, err
	}
	defer func() { _ = database.Close() }()
	projects := []string{project}
	if project == "" {
		if projects, err = database.NotImported(ctx); err != nil {
			return DocumentList{}, err
		}
		projects = slices.DeleteFunc(projects, outOfReach(ctx, projects))
	}
	for _, project := range projects {
		if err := importDocuments(ctx, database, project); err != nil {
			slog.Warn("could not find all earlier documents", "project", project, "err", err)
		}
	}
	saved, err := database.Documents(ctx, project)
	if err != nil {
		return DocumentList{}, err
	}
	list := DocumentList{Folders: map[string][]string{}}
	in := map[string]bool{}
	if project != "" {
		in[db.ProjectPath(project)] = true
	}
	var folders []string
	for _, doc := range saved {
		folders = append(folders, doc.Project, doc.Workspace)
	}
	away := outOfReach(ctx, folders)
	for _, doc := range saved {
		in[doc.Project] = true
		list.Documents = append(list.Documents, documentOf(doc, away))
	}
	if list.Chats, err = chatTitles(ctx, database, in); err != nil {
		return DocumentList{}, err
	}
	for project := range in {
		if list.Folders[project], err = database.DocumentFolders(ctx, project); err != nil {
			return DocumentList{}, err
		}
	}
	return list, nil
}

// FindDocument returns a document as it is now.
func FindDocument(ctx context.Context, d Document) (Document, error) {
	var found Document
	err := withDocuments(d.Project, func(database *db.DB) error {
		saved, err := database.Document(ctx, d.ID)
		found = documentOf(saved, nowhere)
		return err
	})
	return found, err
}

// withDocuments opens the database for a project.
func withDocuments(project string, fn func(*db.DB) error) error {
	database, err := db.OpenFor(project)
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return fn(database)
}

// outOfReach reports which of folders don't answer.
func outOfReach(ctx context.Context, folders []string) func(string) bool {
	away := reach.Away(ctx, folders)
	return func(folder string) bool { return slices.Contains(away, folder) }
}

// nowhere is for [documentOf] when the caller waits for every folder.
func nowhere(string) bool { return false }

// documentOf finds the file of a document. away says which folders don't answer.
func documentOf(saved db.Document, away func(string) bool) Document {
	d := Document{
		ID: saved.ID, Project: saved.Project, Path: saved.Path, Title: saved.Title, Folder: saved.Folder, Shown: saved.Updated, workspace: saved.Workspace,
	}
	d.locate(away)
	return d
}

// locate finds the file. A mock-up is in the library. Any other file can be in the project and
// in the worktree that showed it, and then the newer one counts.
func (d *Document) locate(away func(string) bool) {
	if d.IsMockup() {
		l, err := libraryOf(d.Project)
		if err == nil && d.takeIfNewer(l.root) {
			return
		}
	}
	for _, folder := range []string{d.workspace, d.Project} {
		if away(folder) {
			d.away = true
			continue
		}
		d.takeIfNewer(folder)
	}
}

// takeIfNewer lets the document be the one in root if there is one, and if that is newer than
// the one it is now.
func (d *Document) takeIfNewer(root string) bool {
	if root == "" || root == d.root {
		return false
	}
	file, err := preview.New(root, nil).File(d.Path)
	if err != nil || d.File != "" && !file.Modified.After(d.Modified) {
		return false
	}
	d.root, d.File, d.Kind, d.Size, d.Modified = root, file.Path, file.Kind, file.Size, file.Modified
	return true
}

// importDocuments makes documents of the mock-ups that a project had before muxon stored
// documents, and of the files that were shown in its sessions. It does so once.
func importDocuments(ctx context.Context, database *db.DB, project string) error {
	done, err := database.Imported(ctx, project)
	if err != nil || done {
		return err
	}
	if _, err := os.Stat(project); err != nil {
		return nil
	}
	l, err := libraryOf(project)
	if err != nil {
		return err
	}
	worktrees, err := database.Worktrees(ctx, project)
	if err != nil {
		return err
	}
	folders := []string{project}
	for _, w := range worktrees {
		folders = append(folders, w.Folder)
	}
	shown, err := database.ShownBefore(ctx, project)
	if err != nil {
		return err
	}
	var failed []error
	for _, f := range shown {
		file, err := preview.New(f.Workspace, nil).File(f.Path)
		if err != nil {
			file, err = preview.New(project, nil).File(f.Path)
		}
		if err != nil {
			continue
		}
		_, err = database.KeepDocument(ctx, db.Document{Project: project, Workspace: f.Workspace, Path: file.Name, SessionID: f.SessionID, Updated: f.At})
		failed = append(failed, err)
	}
	for _, folder := range folders {
		if names, err := mockup.Names(folder); err == nil && len(names) > 0 {
			failed = append(failed, l.sync(ctx, database, folder, false))
		}
	}
	return errors.Join(append(failed, database.SetImported(ctx, project))...)
}

// KeepShown makes a document of a file that was shown to the user in a session, or that a
// session without a user wants to show. project is the folder of the project, and workspace
// the one that the session works in.
func KeepShown(ctx context.Context, project, workspace, sessionID, file string) error {
	return withDocuments(project, func(database *db.DB) error {
		if err := importDocuments(ctx, database, project); err != nil {
			slog.Warn("could not find all earlier documents", "project", project, "err", err)
		}
		if _, err := database.KeepDocument(ctx, db.Document{Project: project, Workspace: workspace, Path: file, SessionID: sessionID}); err != nil {
			return err
		}
		if !mockup.Named(file) {
			return nil
		}
		l, err := libraryOf(project)
		if err != nil {
			return err
		}
		return l.sync(ctx, database, workspace, false)
	})
}

// ErrOutsideProject means that a file can't be a document of a project, because it is in
// another folder.
var ErrOutsideProject = errors.New("only files in the folder of the project can be documents of it")

// AddDocument makes a document of a file in the project, or in one of its worktrees. file is
// absolute or relative to the project.
func AddDocument(ctx context.Context, project, file string) (Document, error) {
	if !filepath.IsAbs(file) {
		file = filepath.Join(project, file)
	}
	var added Document
	err := withDocuments(project, func(database *db.DB) error {
		worktrees, err := database.Worktrees(ctx, project)
		if err != nil {
			return err
		}
		folders := []string{db.ProjectPath(project)}
		for _, w := range worktrees {
			folders = append(folders, w.Folder)
		}
		file, at := db.ProjectPath(file), ""
		for _, folder := range folders {
			if rel, err := filepath.Rel(folder, file); err == nil && filepath.IsLocal(rel) && len(folder) > len(at) {
				at = folder
			}
		}
		if at == "" {
			return ErrOutsideProject
		}
		rel, err := filepath.Rel(at, file)
		if err != nil {
			return err
		}
		found, err := preview.New(at, nil).File(rel)
		if err != nil {
			return err
		}
		id, err := database.KeepDocument(ctx, db.Document{Project: project, Workspace: at, Path: found.Name})
		if err != nil {
			return err
		}
		saved, err := database.Document(ctx, id)
		added = documentOf(saved, nowhere)
		return err
	})
	return added, err
}

const maxDocumentName = 200

// cleanName returns a name that a user typed for a document or a folder.
func cleanName(name string) (string, error) {
	name = strings.Join(strings.Fields(name), " ")
	if len(name) > maxDocumentName {
		return "", fmt.Errorf("a name can have %d characters at most", maxDocumentName)
	}
	return name, nil
}

// RenameDocument gives a document a name. An empty one brings back the name of its file, which
// stays the same in any case.
func RenameDocument(ctx context.Context, d Document, title string) error {
	title, err := cleanName(title)
	if err != nil {
		return err
	}
	return withDocuments(d.Project, func(database *db.DB) error { return database.RenameDocument(ctx, d.ID, title) })
}

// MoveDocument puts a document into a folder of its project, which is made if it is new. An
// empty name takes it out of its folder. The file stays where it is.
func MoveDocument(ctx context.Context, d Document, folder string) error {
	folder, err := cleanName(folder)
	if err != nil {
		return err
	}
	return withDocuments(d.Project, func(database *db.DB) error { return database.MoveDocument(ctx, d.ID, folder) })
}

// RemoveDocument takes a document off the list. Its file stays, except that a mock-up is
// removed as a whole. muxon keeps a copy of that for 30 days.
func RemoveDocument(ctx context.Context, d Document) error {
	return withDocuments(d.Project, func(database *db.DB) error {
		doc, err := database.Document(ctx, d.ID)
		if err != nil {
			return err
		}
		name := mockup.Name(doc.Path)
		if name == "" {
			return database.RemoveDocument(ctx, d.ID)
		}
		l, err := libraryOf(doc.Project)
		if err != nil {
			return err
		}
		unlock, err := l.lock(ctx)
		if err != nil {
			return err
		}
		defer unlock()
		return l.remove(ctx, database, name)
	})
}

// DescribeRemoval says what [RemoveDocument] does with the document.
func (d Document) DescribeRemoval() string {
	if d.IsMockup() {
		return fmt.Sprintf("This deletes the mock-up %q for every session of the project. muxon keeps a copy of its files for 30 days.", mockup.Name(d.Path))
	}
	return "This only takes it off the list. The file stays where it is."
}

// AddDocumentFolder makes a folder for documents in a project.
func AddDocumentFolder(ctx context.Context, project, name string) error {
	name, err := cleanName(name)
	if err != nil {
		return err
	}
	if name == "" {
		return errors.New("a folder needs a name")
	}
	return withDocuments(project, func(database *db.DB) error { return database.AddDocumentFolder(ctx, project, name) })
}

// RenameDocumentFolder renames a folder. If the project has one with the new name, the two
// become one.
func RenameDocumentFolder(ctx context.Context, project, from, to string) error {
	to, err := cleanName(to)
	if err != nil {
		return err
	}
	if to == "" {
		return errors.New("a folder needs a name")
	}
	return withDocuments(project, func(database *db.DB) error { return database.RenameDocumentFolder(ctx, project, from, to) })
}

// RemoveDocumentFolder removes a folder. Its documents stay in the project.
func RemoveDocumentFolder(ctx context.Context, project, name string) error {
	return withDocuments(project, func(database *db.DB) error { return database.RemoveDocumentFolder(ctx, project, name) })
}

// ExportFormat is a type of file that a document can become.
type ExportFormat = export.Format

// ExportFormats returns what a document of a kind can become. It is empty if muxon can't
// export it.
func ExportFormats(kind DocumentKind) []ExportFormat { return export.Formats(kind) }

// ExportName is the name that a file gets by default when the document becomes one of that
// format.
func (d Document) ExportName(format ExportFormat) string {
	name := strings.Map(func(r rune) rune {
		if r < ' ' || strings.ContainsRune(`/\:*?"<>|`, r) {
			return '-'
		}
		return r
	}, strings.TrimSuffix(d.Name(), path.Ext(d.Path)))
	return cmp.Or(strings.Trim(name, ". "), "document") + "." + string(format)
}

// ExportDocument writes a document into a file of another type, which the extension of the
// file says. It replaces a file that is there.
func ExportDocument(ctx context.Context, d Document, file string) error {
	format, err := export.FormatOf(file)
	if err != nil {
		return err
	}
	doc, err := FindDocument(ctx, d)
	if err != nil {
		return err
	}
	if doc.Missing() {
		return &MissingError{Path: doc.Path}
	}
	opt, err := director.BrowserOptions(doc.Project)
	if err != nil {
		return err
	}
	server := preview.New(doc.root, nil)
	defer func() {
		if err := server.Close(); err != nil {
			slog.Warn("could not end an export", "err", err)
		}
	}()
	content, err := export.File(ctx, server, doc.Path, format, opt)
	if err != nil {
		return err
	}
	if err := os.WriteFile(file, content, 0o644); err != nil {
		return fmt.Errorf("export %s: %w", doc.Name(), err)
	}
	return nil
}

// OpenInProgram opens the file of the document in the program that the user has for it. It
// refuses a file that would run as a program itself.
func (d Document) OpenInProgram() error {
	if d.Missing() {
		return &MissingError{Path: d.Path}
	}
	return OpenInProgram(d.File)
}

// OpenInProgram is [Document.OpenInProgram] for a file that was shown.
func OpenInProgram(file string) error {
	err := subproc.OpenDocument(file)
	if errors.Is(err, subproc.ErrProgram) {
		return fmt.Errorf("muxon does not start %s, because it is a program", filepath.Base(file))
	}
	return err
}

// MissingError means that the file of a document is gone.
type MissingError struct{ Path string }

func (e *MissingError) Error() string { return fmt.Sprintf("the file %s is gone", e.Path) }

// DocumentViewer opens documents outside a session. The zero value is ready to use.
type DocumentViewer struct {
	mu      sync.Mutex
	servers map[string]*preview.Server
}

// OpenDocument returns a page that shows the document as it is now.
func (v *DocumentViewer) OpenDocument(ctx context.Context, d Document) (PreviewOpened, error) {
	doc, err := FindDocument(ctx, d)
	if err != nil {
		return PreviewOpened{}, err
	}
	return v.open(doc)
}

func (v *DocumentViewer) open(doc Document) (PreviewOpened, error) {
	if doc.Missing() {
		return PreviewOpened{}, &MissingError{Path: doc.Path}
	}
	return v.openIn(doc.root, doc.Path)
}

// OpenNear opens a file of the folder that page is in, such as one that page has a link to.
// name is relative to the same folder as the path of page.
func (v *DocumentViewer) OpenNear(page PreviewOpened, name string) (PreviewOpened, error) {
	return v.openIn(page.Root(), name)
}

func (v *DocumentViewer) openIn(root, name string) (PreviewOpened, error) {
	return openPage(v.serverOf(root), name)
}

func (v *DocumentViewer) serverOf(root string) *preview.Server {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.servers == nil {
		v.servers = map[string]*preview.Server{}
	}
	server := v.servers[root]
	if server == nil {
		server = preview.New(root, nil)
		v.servers[root] = server
	}
	return server
}

// Close ends the addresses of the documents.
func (v *DocumentViewer) Close() error {
	v.mu.Lock()
	defer v.mu.Unlock()
	var failed []error
	for _, server := range v.servers {
		failed = append(failed, server.Close())
	}
	v.servers = nil
	return errors.Join(failed...)
}

// OpenDocument opens a document of the project in the session. If it is a mock-up, the next
// goal is about that one. It sends no event.
func (s *Session) OpenDocument(ctx context.Context, d Document) (PreviewOpened, error) {
	doc, err := FindDocument(ctx, d)
	if err != nil {
		return PreviewOpened{}, err
	}
	if s.hasCopy(doc) {
		return s.OpenPreview(doc.Path)
	}
	page, err := s.pages.others.open(doc)
	s.noteMockup(page, err)
	return page, err
}

// OpenNear is [DocumentViewer.OpenNear] in the session. If it opens a mock-up, the next goal is
// about that one.
func (s *Session) OpenNear(page PreviewOpened, name string) (PreviewOpened, error) {
	if s.InWorkspace(page) {
		return s.OpenPreview(name)
	}
	page, err := s.pages.others.OpenNear(page, name)
	s.noteMockup(page, err)
	return page, err
}

// InWorkspace reports whether a page shows a file of the workspace itself, and not a document
// that is elsewhere.
func (s *Session) InWorkspace(page PreviewOpened) bool { return s.pages.server.Root() == page.Root() }

// noteMockup remembers a mock-up that was opened outside the workspace. The next goal gets a
// copy of it there.
func (s *Session) noteMockup(page PreviewOpened, err error) {
	if err != nil || !mockup.Named(page.Path) {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pages.note(page, s.goals)
}

// hasCopy reports whether the session should show the file in its own workspace. For a mock-up
// that is so while its copy there is the same as the shared one, so that the page changes with
// the work of the model.
func (s *Session) hasCopy(doc Document) bool {
	if doc.Missing() || doc.root == db.ProjectPath(s.opt.Workspace) {
		_, err := s.pages.server.File(doc.Path)
		return err == nil
	}
	if !doc.IsMockup() {
		return false
	}
	here, err := mockup.Digest(s.opt.Workspace, mockup.Name(doc.Path))
	if err != nil || here == "" {
		return false
	}
	if s.Running() {
		return true
	}
	shared, err := mockup.Digest(doc.root, mockup.Name(doc.Path))
	return err == nil && shared == here
}

// syncMockups shares the mock-ups of the session with the others of the project. A goal also
// runs without them.
func (s *Session) syncMockups(ctx context.Context) {
	if err := syncMockups(ctx, s.DocumentsFolder(), s.opt.Workspace); err != nil {
		slog.Warn("the mock-ups of the project are not up to date", "workspace", s.opt.Workspace, "err", err)
	}
}

// keepShown makes a document of a file that the model shows.
func (s *Session) keepShown(ctx context.Context, file string) error {
	return KeepShown(ctx, s.DocumentsFolder(), s.opt.Workspace, s.opt.ID, file)
}

// ProjectOf returns the project that a folder belongs to: the folder itself, unless it is a
// worktree of muxon.
func ProjectOf(ctx context.Context, folder string) string {
	w, err := WorktreeOf(ctx, folder)
	if err != nil {
		slog.Warn("could not find the project of the worktree", "folder", folder, "err", err)
	}
	if w == nil {
		return folder
	}
	return w.Project
}

// ShareDocuments is for a goal that runs without a [Session]. It brings the mock-ups of the
// project to the workspace. keep makes a document of a file that the model shows, and done
// shares what the goal changed in the mock-ups.
func ShareDocuments(ctx context.Context, workspace, sessionID string) (keep func(ctx context.Context, file string) error, done func()) {
	project := ProjectOf(ctx, workspace)
	share := func(ctx context.Context) {
		if err := syncMockups(ctx, project, workspace); err != nil {
			slog.Warn("the mock-ups of the project are not up to date", "workspace", workspace, "err", err)
		}
	}
	share(ctx)
	return func(ctx context.Context, file string) error {
			return KeepShown(ctx, project, workspace, sessionID, file)
		},
		func() { share(context.WithoutCancel(ctx)) }
}
