package ui

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

// twoPages is a PDF file with two empty pages.
func twoPages() string {
	var out bytes.Buffer
	var at []int
	out.WriteString("%PDF-1.4\n")
	for i, object := range []string{
		"<< /Type /Catalog /Pages 2 0 R >>", "<< /Type /Pages /Kids [3 0 R 4 0 R] /Count 2 >>",
		"<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 300] >>", "<< /Type /Page /Parent 2 0 R /MediaBox [0 0 200 300] >>",
	} {
		at = append(at, out.Len())
		fmt.Fprintf(&out, "%d 0 obj\n%s\nendobj\n", i+1, object)
	}
	start := out.Len()
	fmt.Fprintf(&out, "xref\n0 %d\n0000000000 65535 f \n", len(at)+1)
	for _, offset := range at {
		fmt.Fprintf(&out, "%010d 00000 n \n", offset)
	}
	fmt.Fprintf(&out, "trailer\n<< /Size %d /Root 1 0 R >>\nstartxref\n%d\n%%%%EOF\n", len(at)+1, start)
	return out.String()
}

// with adds files to a project and makes documents of them. It returns their IDs.
func with(t *testing.T, project string, files map[string]string) map[string]string {
	t.Helper()
	ids := map[string]string{}
	for name, text := range files {
		write(t, project, name, text)
		d, err := app.AddDocument(t.Context(), project, name)
		if err != nil {
			t.Fatal(err)
		}
		ids[name] = d.ID
	}
	return ids
}

// openDocs returns a window with the list of the documents of a project.
func openDocs(t *testing.T, files map[string]string) (*testWindow, *systemView, map[string]string) {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	w := open(t, Options{})
	session := newSession(t, nil)
	ids := with(t, session.Workspace(), files)
	w.show(session)
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Docs")
	for _, id := range ids {
		w.waitFor("docs-open-" + id)
	}
	return w, &systemView{w: w}, ids
}

func (w *testWindow) waitFor(id string) {
	w.t.Helper()
	w.wait(id, func() bool { _, ok := w.ui.Lookup(id); return ok })
}

// names are the lines of a list, each with its indent as spaces.
func (v *docsView) names() []string {
	var names []string
	for _, row := range v.rows {
		names = append(names, strings.Repeat(" ", int(row.indent/folderIndent))+row.name)
	}
	return names
}

func (w *testWindow) documentsAre(v *docsView, want ...string) {
	w.t.Helper()
	w.wait(fmt.Sprintf("list %q", want), func() bool { return slices.Equal(v.names(), want) })
}

func (w *testWindow) says(v *docsView, want string) {
	w.t.Helper()
	w.wait("message "+want, func() bool { return strings.Contains(v.notice.text.Get(), want) })
}

func TestOpenDocumentsOfTheProject(t *testing.T) {
	w, system, ids := openDocs(t, map[string]string{
		"page.html": "<p>page.html", "docs/notes.md": "# All about quux", "code.zz": "plain words", "print.pdf": twoPages(), "data.zz9": "\x00\x01\x02",
	})
	v := w.docs().docsView
	system.draw()
	if v.hasPage.Get() || system.made != 0 {
		t.Error("a new session starts with a page and not with the list")
	}
	open := func(name string) { w.t.Helper(); w.click("docs-open-" + ids[name]) }
	back := func() {
		w.t.Helper()
		w.click("docs-list")
		system.until("the list", func() bool { return v.hasList.Get() && !v.hasPage.Get() && system.page == "" })
	}

	open("page.html")
	system.showsFile("page.html")
	back()
	open("docs/notes.md")
	w.reads("All about quux")
	back()
	open("code.zz")
	system.until("the text", func() bool { return strings.Contains(system.page, "code.zz") })
	back()

	open("print.pdf")
	w.wait("the PDF", v.hasPDF.Get)
	system.draw()
	if v.pdf.PageCount() != 2 || system.page != "" {
		t.Errorf("the PDF has %d pages, and the web view shows %q", v.pdf.PageCount(), system.page)
	}
	v.pdf.SetPage(1)
	first := v.pdf
	write(t, w.chat.session.Workspace(), "print.pdf", twoPages()+"\n")
	w.wait("the changed PDF", func() bool { return v.pdf != nil && v.pdf != first })
	if v.pdf.Page() != 1 {
		t.Errorf("after a change the PDF is at page %d, want 1", v.pdf.Page())
	}
	write(t, w.chat.session.Workspace(), "print.pdf", "%PDF-1.4 but broken")
	w.says(v, "can't show this PDF")
	back()

	started, shown := make(chan string, 1), make(chan string, 1)
	w.openProgram = func(file string) error { started <- filepath.Base(file); return nil }
	w.showFile = func(file string) error { shown <- filepath.Base(file); return nil }
	open("data.zz9")
	w.wait("the card", v.hasCard.Get)
	w.click("docs-card-program")
	w.click("docs-card-reveal")
	if a, b := <-started, <-shown; a != "data.zz9" || b != "data.zz9" {
		t.Errorf("opened %s and showed %s", a, b)
	}
	if v.isForBrowser.Get() || !v.isForProgram.Get() {
		t.Error("a file that has no page is offered to the browser")
	}
	w.click("docs-back")
	w.wait("the PDF before it", func() bool { return v.page.Path == "print.pdf" })
	back()
	w.noProblems()
}

func TestSessionsShareDocuments(t *testing.T) {
	w, system, ids := openDocs(t, map[string]string{"page.html": "<p>page.html"})
	first := w.chat.session
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	w.show(app.NewSession(app.SessionOptions{Workspace: first.Workspace(), Trusted: true, Connection: app.Connection{Manifest: manifest}}))
	w.documentsAre(w.docs().docsView, "page.html")
	w.click("docs-open-" + ids["page.html"])
	system.showsFile("page.html")
	w.show(newSession(t, nil))
	w.documentsAre(w.docs().docsView)
	w.closeChat()
	w.layout()
	if !strings.Contains(w.text(), "Open a project to see its documents.") || w.docs().canAdd.Get() {
		t.Errorf("without a project the tab says:\n%s", w.text())
	}
	w.noProblems()
}

func TestOrganizeDocuments(t *testing.T) {
	w, _, ids := openDocs(t, map[string]string{"a.md": "# A", "b.md": "# B"})
	v, project := w.docs().docsView, w.chat.session.Workspace()
	act := func(id string, labels ...string) {
		t.Helper()
		w.waitFor(id)
		w.click(id)
		for _, label := range labels {
			w.choose(label)
		}
	}
	answer := func(text string) {
		t.Helper()
		if err := w.ui.KeyDownWithModifiers(fluidui.KeyA, fluidui.Modifiers{Control: true, Meta: runtime.GOOS == "darwin"}); err != nil {
			t.Fatal(err)
		}
		w.fill("ask-text", text)
		w.keys(fluidui.KeyEnter)
	}
	a, b := "docs-menu-doc-"+ids["a.md"], "docs-menu-doc-"+ids["b.md"]

	act(a, "Rename…")
	answer("The zorp plan")
	w.wait("the new name", func() bool { return slices.Contains(v.names(), "The zorp plan") })
	act(a, "Move to a folder", "New folder…")
	answer("Plans")
	w.documentsAre(v, "Plans", " The zorp plan", "b.md")
	act(b, "Move to a folder", "Plans")
	w.wait("the folder with both", func() bool { return len(v.rows) == 3 && v.rows[2].indent > 0 })
	act(b, "Move to a folder", "No folder")
	w.documentsAre(v, "Plans", " The zorp plan", "b.md")

	w.click("docs-place-0")
	w.documentsAre(v, "Plans", "b.md")
	w.fill("docs-search", "zorp")
	w.documentsAre(v, "Plans", " The zorp plan")
	w.fill("docs-search", " quux")
	w.documentsAre(v)
	if !strings.Contains(w.text(), "No document has “zorp quux”") {
		t.Errorf("a search without a result says:\n%s", w.text())
	}
	v.searched.Set("")
	v.search()
	w.click("docs-place-0")

	act("docs-menu-place-0", "Rename…")
	answer("Ideas")
	w.documentsAre(v, "Ideas", " The zorp plan", "b.md")
	act("docs-menu-place-0", "Remove the folder")
	w.wait("the list without a folder", func() bool { return len(v.rows) == 2 && v.rows[0].indent == 0 })
	w.click("docs-new-folder")
	answer("Later")
	w.wait("the empty folder", func() bool { return len(v.rows) == 3 && v.rows[0].detail == "empty" })

	saved := filepath.Join(t.TempDir(), "out")
	w.saveFile = func(name string) (string, error) {
		if name != "The zorp plan.docx" {
			t.Errorf("the suggested name is %q", name)
		}
		return saved, nil
	}
	act(a, "Export as Word…")
	w.says(v, "Saved as "+saved+".docx")
	if content, err := os.ReadFile(saved + ".docx"); err != nil || !bytes.HasPrefix(content, []byte("PK")) {
		t.Errorf("the export has %d bytes, %v", len(content), err)
	}

	write(t, project, "c.md", "# C")
	outside := filepath.Join(t.TempDir(), "other.md")
	w.pickDocuments = func(folder string) ([]string, error) {
		if folder != project {
			t.Errorf("the dialog starts in %s", folder)
		}
		return []string{filepath.Join(project, "c.md"), outside}, nil
	}
	w.click("docs-add")
	w.wait("the new document", func() bool { return slices.Contains(v.names(), "c.md") })
	if got := w.problems(); len(got) != 1 || !strings.Contains(got[0], "other.md") || !strings.Contains(got[0], "in the folder of the project") {
		t.Errorf("a file of another folder: %q", got)
	}

	w.click("docs-open-" + ids["b.md"])
	w.reads("# B")
	act("docs-page-menu", "Remove…")
	w.click("ask-1")
	w.wait("the list without it", func() bool { return v.hasList.Get() && !slices.Contains(v.names(), "b.md") })
	if _, err := os.Stat(filepath.Join(project, "b.md")); err != nil {
		t.Errorf("the file is gone, too: %v", err)
	}
}

func TestDocumentsOfAllProjects(t *testing.T) {
	w, system, ids := openDocs(t, map[string]string{"page.html": "<p>page.html"})
	other := t.TempDir()
	more := with(t, other, map[string]string{"notes.md": "See [the rest](more.md) or [the code](main.zz).", "gone.md": "x"})
	write(t, other, "more.md", "# The rest")
	write(t, other, "main.zz", "plain words")
	if err := os.Remove(filepath.Join(other, "gone.md")); err != nil {
		t.Fatal(err)
	}
	w.click("docs-open-" + ids["page.html"])
	system.showsFile("page.html")

	v := w.documents.docsView
	w.click("documents-open")
	first := w.chat.session.Workspace()
	w.wait("both projects", func() bool { return len(v.rows) == 5 })
	system.until("end of the page behind the documents", func() bool { return system.page == "" })
	names := v.names()
	if names[0] != filepath.Base(other) || names[3] != filepath.Base(first) || names[4] != " page.html" {
		t.Errorf("the list has %q", names)
	}
	if text := w.text(); strings.Contains(text, "Panel beside the chat") && w.panel.told != nil {
		t.Error("the panel is still on the screen")
	}

	w.click("documents-open-" + more["notes.md"])
	w.wait("the notes", func() bool { return v.hasText.Get() })
	v.follows("more.md")
	w.wait("the linked file", func() bool { return v.hasText.Get() && strings.Contains(v.text.Text(), "The rest") })
	v.follows("nothing.zz")
	w.says(v, "leads to nothing")
	v.follows("main.zz")
	system.until("the code", func() bool { return strings.Contains(system.page, "main.zz") })
	w.click("documents-list")
	system.until("the list", func() bool { return v.hasList.Get() && system.page == "" })
	w.click("documents-open-" + more["gone.md"])
	w.says(v, "gone.md is gone")

	w.click("documents-open-" + ids["page.html"])
	system.showsPage("page.html")
	w.click("documents-close")
	system.showsFile("page.html")
	if w.documents.isOpen.Get() || !w.uncovered.Get() || w.ui.Focused() != "prompt::input" {
		t.Errorf("after closing, the focus is on %q", w.ui.Focused())
	}

	w.click("documents-open")
	w.click("settings-open")
	if w.documents.isOpen.Get() || !w.settings.open.Get() || w.uncovered.Get() {
		t.Error("the settings do not take the place of the documents")
	}
	w.click("documents-open")
	if !w.documents.isOpen.Get() || w.settings.open.Get() {
		t.Error("the documents do not take the place of the settings")
	}
	w.show(newSession(t, nil))
	w.layout()
	if w.documents.isOpen.Get() || !w.uncovered.Get() {
		t.Error("the documents cover a session that was opened")
	}
	w.noProblems()
}

func TestManyDocuments(t *testing.T) {
	files := map[string]string{}
	for i := range someDocuments + 5 {
		files[fmt.Sprintf("notes/%03d.md", i)] = "x"
	}
	t.Setenv("MUXON_HOME", t.TempDir())
	w := open(t, Options{})
	session := newSession(t, nil)
	with(t, session.Workspace(), files)
	w.show(session)
	w.click("panel-toggle")
	w.layout()
	w.turnToTab("Docs")
	v := w.docs().docsView
	w.wait("a part of the list", func() bool { return len(v.rows) == someDocuments })
	w.click("docs-more")
	w.wait("the rest", func() bool { return len(v.rows) == len(files) })
	if _, more := w.ui.Lookup("docs-more"); more {
		t.Error("the whole list offers more")
	}
	w.noProblems()
}

func TestMenusOfTheListStayOpen(t *testing.T) {
	w, _, ids := openDocs(t, map[string]string{"a.md": "# A"})
	v := w.docs().docsView
	w.click("docs-menu-doc-" + ids["a.md"])
	with(t, w.chat.session.Workspace(), map[string]string{"b.md": "# B"})
	v.refresh()
	w.wait("the new document", func() bool { return len(v.found.Documents) == 2 })
	if len(w.menu()) == 0 || len(v.rows) != 1 {
		t.Errorf("the menu closed, or the list has %q", v.names())
	}
	w.keys(fluidui.KeyEscape)
	w.wait("both documents", func() bool { return len(v.rows) == 2 })
	w.noProblems()
}

func TestSaveDialogWithoutAnAnswer(t *testing.T) {
	w, _, ids := openDocs(t, map[string]string{"a.md": "# A"})
	asked := make(chan bool, 2)
	w.saveFile = func(string) (string, error) { asked <- true; return "", nil }
	w.click("docs-menu-doc-" + ids["a.md"])
	w.choose("Export as PDF…")
	<-asked
	w.saveFile = func(string) (string, error) { return "", errors.New("no dialog") }
	w.click("docs-menu-doc-" + ids["a.md"])
	w.choose("Export as PDF…")
	w.wait("the error", func() bool { return len(w.problems()) == 1 })
	if w.docs().notice.shown.Get() {
		t.Errorf("the tab says %q", w.docs().notice.text.Get())
	}
}
