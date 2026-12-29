package ui

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/PLACEHOLDER/muxon/harness/desktop/internal/files"
	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/checkpoint"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

// filesTab returns the tab with the files.
func (w *testWindow) filesTab() *filesTab {
	w.t.Helper()
	for _, tab := range w.panel.tabs {
		if v, ok := tab.(*filesTab); ok {
			return v
		}
	}
	w.t.Fatal("no tab with files")
	return nil
}

// openFiles opens the panel at the files.
func (w *testWindow) openFiles() {
	w.t.Helper()
	if w.panel.side == 0 {
		w.click("panel-toggle")
	}
	w.layout()
	w.layout()
	if err := w.ui.SetTabsValue("panel-tabs", "Files"); err != nil {
		w.t.Fatal(err)
	}
	w.layout()
}

// rows returns the rows of the tree that are on the screen, each with a space for every
// folder around it.
func (w *testWindow) rows() []string {
	var rows []string
	for _, node := range w.ui.AccessibilityTree() {
		if node.Role == fluidui.AccessibilityTreeItem {
			rows = append(rows, strings.Repeat(" ", node.Level-1)+node.Name)
		}
	}
	return rows
}

// hasRows waits until the tree has these rows.
func (w *testWindow) hasRows(what string, want ...string) {
	w.t.Helper()
	w.wait(what, func() bool { return slices.Equal(w.rows(), want) })
}

// pickRow opens a row of the tree the way a screen reader does.
func (w *testWindow) pickRow(name string) {
	w.t.Helper()
	for _, node := range w.ui.AccessibilityTree() {
		if node.Role == fluidui.AccessibilityTreeItem && node.Name == name && w.ui.PerformAccessibilityAction(node.ID, fluidui.AccessibilityActivate) {
			w.layout()
			return
		}
	}
	w.t.Fatalf("no row %q in %q", name, w.rows())
}

// pressRow clicks a row of the tree with the mouse.
func (w *testWindow) pressRow(name string) {
	w.t.Helper()
	bounds, there := w.filesTab().tree.RowBounds(nodeID(name))
	if !there {
		w.t.Fatalf("no row for %q in %q", name, w.rows())
	}
	x, y := bounds.X+bounds.W/2, bounds.Y+bounds.H/2
	w.ui.PointerDown(x, y)
	w.ui.PointerUp(x, y)
	w.layout()
}

// turnFolder opens or closes a folder and leaves the selection where it is, as the arrow
// before its name does.
func (w *testWindow) turnFolder(name string, open bool) {
	w.t.Helper()
	v := w.filesTab()
	if err := v.tree.SetExpanded(nodeID(name), open); err != nil {
		w.t.Fatal(err)
	}
	v.expanded(fluidui.TreeExpansion{ID: nodeID(name), Expanded: open})
}

// filesOf returns a window that shows the files of a new project.
func filesOf(t *testing.T, content map[string]string) (*testWindow, *app.Session) {
	t.Helper()
	session := newSession(t, nil)
	entries, err := os.ReadDir(session.Workspace())
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if err := os.RemoveAll(filepath.Join(session.Workspace(), entry.Name())); err != nil {
			t.Fatal(err)
		}
	}
	for name, text := range content {
		write(t, session.Workspace(), name, text)
	}
	w := open(t, Options{})
	w.show(session)
	w.layout()
	w.openFiles()
	return w, session
}

func (w *testWindow) noProblems() {
	w.t.Helper()
	if problems := w.problems(); len(problems) > 0 {
		w.t.Errorf("errors: %v", problems)
	}
}

func TestBrowseAndReadFiles(t *testing.T) {
	w, session := filesOf(t, map[string]string{
		"b/deep/x.go": "package x\n", "b/file10": "", "b/file2": "zorp\n", "a.txt": "one\r\ntwo\r\n", ".gitignore": "*.log\n", "z.log": "",
	})
	w.hasRows("tree", "b", ".gitignore", "a.txt", "z.log")
	if !w.widget("files-file").Hidden {
		t.Error("a file is open at the start")
	}
	w.pressRow("b")
	w.hasRows("open folder", "b", " deep", " file2", " file10", ".gitignore", "a.txt", "z.log")
	w.pressRow("b")
	w.hasRows("closed folder", "b", ".gitignore", "a.txt", "z.log")
	w.pickRow("b")
	w.hasRows("folder opened again", "b", " deep", " file2", " file10", ".gitignore", "a.txt", "z.log")

	w.pressRow("a.txt")
	w.wait("text", w.shows("one\ntwo"))
	if widget := w.widget("files-title"); widget.Text != "a.txt" {
		t.Errorf("the title is %q", widget.Text)
	}
	tree, _ := w.ui.Bounds("files-list")
	file, _ := w.ui.Bounds("files-file")
	if tree.H < 100 || file.H < 100 || file.Y < tree.Y+tree.H {
		t.Errorf("the tree is at %+v and the file at %+v", tree, file)
	}
	w.click("files-copy")
	if w.clipboard.text != "one\r\ntwo\r\n" {
		t.Errorf("copied %q", w.clipboard.text)
	}
	w.click("files-copy-path")
	if want := filepath.Join(session.Workspace(), "a.txt"); w.clipboard.text != want {
		t.Errorf("copied the path %q, want %q", w.clipboard.text, want)
	}
	shown := make(chan string, 1)
	w.showFile = func(file string) error { shown <- file; return nil }
	w.click("files-reveal")
	if got, want := <-shown, filepath.Join(session.Workspace(), "a.txt"); got != want {
		t.Errorf("showed %s, want %s", got, want)
	}

	w.pickRow("deep")
	w.hasRows("folder in a folder", "b", " deep", "  x.go", " file2", " file10", ".gitignore", "a.txt", "z.log")
	w.pickRow("x.go")
	w.wait("other file", w.shows("package x"))
	if title := w.widget("files-title").Text; title != "x.go · b/deep" {
		t.Errorf("the title is %q", title)
	}
	w.click("files-close")
	if !w.widget("files-file").Hidden || w.shows("package x")() {
		t.Errorf("the file is still there:\n%s", w.text())
	}
	w.noProblems()
}

func TestFilesByKeyboard(t *testing.T) {
	w, _ := filesOf(t, map[string]string{"a/one": "1", "a/two": "zorp", "b": "quux"})
	w.hasRows("tree", "a", "b")
	if err := w.ui.Focus("files-tree"); err != nil {
		t.Fatal(err)
	}
	w.pressKey(fluidui.KeyRight, fluidui.Modifiers{})
	w.hasRows("folder", "a", " one", " two", "b")
	w.pressKey(fluidui.KeyDown, fluidui.Modifiers{})
	w.pressKey(fluidui.KeyDown, fluidui.Modifiers{})
	if !w.widget("files-file").Hidden {
		t.Error("the arrows open files")
	}
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
	w.wait("text", w.shows("zorp"))
	if focus := w.ui.Focused(); focus != "files-tree" {
		t.Errorf("after opening a file the focus is on %q", focus)
	}
	if err := w.ui.Focus("files-close"); err != nil {
		t.Fatal(err)
	}
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
	if focus := w.ui.Focused(); focus != "files-tree" || !w.widget("files-file").Hidden {
		t.Errorf("after closing the file the focus is on %q", focus)
	}
	w.pressKey(fluidui.KeyLeft, fluidui.Modifiers{})
	w.pressKey(fluidui.KeyEnter, fluidui.Modifiers{})
	w.hasRows("closed folder", "a", "b")
	w.noProblems()
}

func TestNamesInTheFilesTab(t *testing.T) {
	w, _ := filesOf(t, map[string]string{"a": "1"})
	w.hasRows("tree", "a")
	w.pickRow("a")
	w.wait("file", func() bool { return !w.widget("files-file").Hidden })
	names := map[string]string{}
	for _, node := range w.ui.AccessibilityTree() {
		names[node.WidgetID] = node.Name
	}
	for id, want := range map[string]string{
		"files-tree": "Files of the project", "files-text": "Text of a", "files-refresh": "Refresh", "files-copy": "Copy the text",
		"files-copy-path": "Copy the path", "files-reveal": "Show in folder", "files-close": "Close the file",
	} {
		if names[id] != want {
			t.Errorf("%s is called %q, want %q", id, names[id], want)
		}
	}
	if names["files-split::handle:0"] == "" {
		t.Error("the line between the tree and the file has no name")
	}
}

func TestFilesKeepUp(t *testing.T) {
	long := strings.Repeat("line\n", 500)
	w, session := filesOf(t, map[string]string{"dir/in/file": long, "dir/other": "", "gone/x": ""})
	folder := session.Workspace()
	w.hasRows("tree", "dir", "gone")
	w.pickRow("dir")
	w.hasRows("folder", "dir", " in", " other", "gone")
	w.pickRow("in")
	w.hasRows("inner folder", "dir", " in", "  file", " other", "gone")
	w.pressRow("dir/in/file")
	w.wait("text", w.shows("line\nline"))
	if err := w.ui.ScrollTo("files-text", 0, 2000); err != nil {
		t.Fatal(err)
	}

	write(t, folder, "new", "")
	if err := os.RemoveAll(filepath.Join(folder, "gone")); err != nil {
		t.Fatal(err)
	}
	write(t, folder, "dir/in/file", "changed\n"+long)
	w.click("files-refresh")
	w.hasRows("changes", "dir", " in", "  file", " other", "new")
	w.wait("changed text", w.shows("changed\nline"))
	v := w.filesTab()
	if at := v.text.Root().ScrollY; at != 2000 {
		t.Errorf("the refresh scrolled the file to %v", at)
	}
	if selected := v.tree.State().Selected; selected != nodeID("dir/in/file") {
		t.Errorf("after the refresh %s is selected", selected)
	}

	if err := os.Remove(filepath.Join(folder, "dir", "in", "file")); err != nil {
		t.Fatal(err)
	}
	w.click("files-refresh")
	w.wait("reason", w.shows("This file is gone"))
	w.hasRows("empty folder", "dir", " in", "  Empty", " other", "new")
	if text := w.text(); strings.Contains(text, "line\nline") || !w.widget("files-copy").Hidden {
		t.Errorf("the text of a file that is gone:\n%s", text)
	}
	shown := make(chan string, 1)
	w.showFile = func(file string) error { shown <- file; return nil }
	w.click("files-reveal")
	if got, want := <-shown, filepath.Join(folder, "dir", "in"); got != want {
		t.Errorf("showed %s, want %s", got, want)
	}
	write(t, folder, "dir/in/file", "back")
	w.click("files-refresh")
	w.wait("file that came back", w.shows("back"))

	w.click("panel-toggle")
	write(t, folder, "while-hidden", "")
	w.layout()
	w.click("panel-toggle")
	w.hasRows("file made while the panel was closed", "dir", " in", "  file", " other", "new", "while-hidden")
	w.noProblems()
}

func TestFilesAfterAGoal(t *testing.T) {
	w := open(t, Options{})
	session, _ := askingSession(t, scripted.FixtureFix()...)
	w.show(session)
	w.layout()
	w.openFiles()
	w.wait("tree", func() bool { return slices.Contains(w.rows(), "sum.go") })
	w.pickRow("sum.go")
	w.wait("text", w.shows("a - b"))
	w.submit("Fix the failing test")
	w.wait("text after the goal", w.shows("a + b"))
	w.noProblems()
}

func TestFilesFollowTheProject(t *testing.T) {
	w := open(t, Options{})
	w.openFiles()
	if !w.shows("Open a project to see its files")() || !w.widget("files-split").Hidden {
		t.Errorf("without a session the tab shows:\n%s", w.text())
	}
	one, two := newSession(t, nil), newSession(t, nil)
	write(t, one.Workspace(), "only/one.txt", "first")
	write(t, two.Workspace(), "only/two.txt", "second")
	w.show(one)
	w.wait("first project", func() bool { return slices.Contains(w.rows(), "only") })
	w.pickRow("only")
	w.wait("folder", func() bool { return slices.Contains(w.rows(), " one.txt") })
	w.pickRow("one.txt")
	w.wait("file", w.shows("first"))

	again := app.NewSession(app.SessionOptions{Workspace: one.Workspace(), Version: "test", Trusted: true})
	w.show(again)
	w.layout()
	if !slices.Contains(w.rows(), " one.txt") || !w.shows("first")() {
		t.Errorf("another session of the project shows:\n%s", w.text())
	}
	write(t, one.Workspace(), "only/three.txt", "")
	w.click("files-refresh")
	w.wait("refresh in the other session", func() bool { return slices.Contains(w.rows(), " three.txt") })

	w.show(two)
	w.wait("second project", func() bool { return slices.Contains(w.rows(), "only") })
	if text := w.text(); strings.Contains(text, "one.txt") || strings.Contains(text, "first") || !w.widget("files-file").Hidden {
		t.Errorf("the second project shows:\n%s", text)
	}
	w.noProblems()
}

func TestLateFileOfAnotherProject(t *testing.T) {
	w, session := filesOf(t, map[string]string{"a": "zorp"})
	w.hasRows("tree", "a")
	v := w.filesTab()
	v.open("a")
	other := newSession(t, nil)
	w.Window.show(other)
	w.wait("other project", func() bool { return slices.Contains(w.rows(), "sum.go") })
	w.t.Cleanup(session.Close)
	if v.at != "" || slices.Contains(w.rows(), "a") {
		t.Errorf("the other project shows %q and %q", v.at, w.rows())
	}
	w.chat.close()
}

func TestFilesThatCannotBeShown(t *testing.T) {
	w, session := filesOf(t, map[string]string{"binary": "a\x00b", "empty": "", "latin": "caf\xe9", "odd\u202ename": "zorp"})
	folder := session.Workspace()
	if err := os.WriteFile(filepath.Join(folder, "huge"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Truncate(filepath.Join(folder, "huge"), 1<<30); err != nil {
		t.Fatal(err)
	}
	reasons := map[string]string{"binary": "not text", "empty": "empty", "latin": "1 byte is not UTF-8", "huge": "too large"}
	if runtime.GOOS != "windows" {
		if err := os.Symlink(t.TempDir(), filepath.Join(folder, "out")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(".", filepath.Join(folder, "round")); err != nil {
			t.Fatal(err)
		}
		reasons["out"], reasons["round"] = "leads out of the project", "leads back to a folder"
		if os.Geteuid() != 0 {
			if err := os.WriteFile(filepath.Join(folder, "locked"), nil, 0); err != nil {
				t.Fatal(err)
			}
			reasons["locked"] = "does not let muxon read"
		}
	}
	w.click("files-refresh")
	w.wait("tree", func() bool { return slices.Contains(w.rows(), "huge") })
	for name, reason := range reasons {
		w.pickRow(name)
		w.wait("reason for "+name, func() bool { return strings.Contains(w.widget("files-notice").Text, reason) })
		if w.widget("files-reveal").Hidden || w.widget("files-copy").Hidden != (name != "latin") {
			t.Errorf("%s has the wrong buttons", name)
		}
	}
	w.pickRow(`"odd\u202ename"`)
	w.wait("odd name", w.shows("zorp"))
	w.noProblems()
}

func TestFilesOfAnUntrustedProject(t *testing.T) {
	folder := t.TempDir()
	write(t, folder, "a.txt", "zorp")
	repository(t, folder)
	w := openProjects(t, Options{Folder: folder})
	w.wait("question", w.shows("Trust this workspace?"))
	w.click("ask-0")
	w.openFiles()
	w.hasRows("tree", ".git", "a.txt")
	w.pickRow("a.txt")
	w.wait("text", w.shows("zorp"))
	w.panel.follow(w.chat)
	w.layout()
	if w.filesTab().at != "a.txt" {
		t.Error("the file closes when the user trusts the folder")
	}
	w.noProblems()
}

func TestOpenAChangedFileInFiles(t *testing.T) {
	w := open(t, Options{})
	session := newSession(t, nil)
	folder := session.Workspace()
	write(t, folder, "deep/er/file.txt", "one\n")
	write(t, folder, "zorp", "")
	repository(t, folder)
	write(t, folder, "deep/er/file.txt", "two\n")
	if err := os.Remove(filepath.Join(folder, "zorp")); err != nil {
		t.Fatal(err)
	}
	write(t, folder, "nested/file", "")
	repository(t, filepath.Join(folder, "nested"))
	w.show(session)
	w.layout()
	w.openChanges(uncommittedView)
	w.wait("changes", func() bool { return len(w.changes().found.files) == 3 })
	turnTo := func(name string) {
		t.Helper()
		if err := w.ui.SetTabsValue("panel-tabs", "Changes"); err != nil {
			t.Fatal(err)
		}
		w.wait("file in the list", func() bool {
			i := slices.IndexFunc(w.changes().found.files, func(c checkpoint.Change) bool { return strings.HasPrefix(c.Path, name) })
			if i >= 0 {
				w.changes().open(i)
			}
			return i >= 0
		})
		w.wait("file "+name, func() bool { return strings.HasPrefix(w.changes().drawn.path, name) })
	}
	turnTo("zorp")
	if !w.widget("changes-open").Hidden {
		t.Error("a deleted file can be opened in Files")
	}
	turnTo("deep")
	w.click("changes-open")
	w.wait("text", func() bool { return w.shows("Text of file.txt")() && w.shows("two")() })
	if !slices.Contains(w.rows(), "  file.txt") || w.filesTab().tree.State().Selected != nodeID("deep/er/file.txt") {
		t.Errorf("the file is not selected in %q", w.rows())
	}
	if focus := w.ui.Focused(); focus != "files-tree" {
		t.Errorf("the focus is on %q", focus)
	}
	turnTo("nested")
	w.click("changes-open")
	w.wait("nested repository", func() bool { return slices.Contains(w.rows(), " file") })
	if !w.widget("files-file").Hidden {
		t.Error("a folder is shown as a file")
	}
	w.noProblems()
}

func TestDivideFilesTab(t *testing.T) {
	w, _ := filesOf(t, map[string]string{"a": "1", "b": "2"})
	w.hasRows("tree", "a", "b")
	w.pickRow("a")
	w.wait("file", func() bool { return !w.widget("files-file").Hidden })
	w.layout()
	line, _ := w.ui.Bounds("files-split::handle:0")
	x, y := line.X+40, line.Y+line.H/2
	w.ui.PointerDown(x, y)
	w.ui.PointerMove(x, y-60)
	w.ui.PointerUp(x, y-60)
	w.layout()
	after, _ := w.ui.Bounds("files-list")
	w.click("files-refresh")
	w.click("files-close")
	w.layout()
	if alone, _ := w.ui.Bounds("files-list"); alone.H < after.H+200 {
		t.Errorf("without a file the tree is only %v high", alone.H)
	}
	w.pickRow("b")
	w.wait("file", func() bool { return !w.widget("files-file").Hidden })
	w.layout()
	if again, _ := w.ui.Bounds("files-list"); again.H-after.H > 1 || after.H-again.H > 1 || line.Y-after.Y-after.H < 50 {
		t.Errorf("the tree was %v high after a drag, and %v beside the next file", after.H, again.H)
	}
	w.noProblems()
}

func TestOpenedRowStaysInView(t *testing.T) {
	content := map[string]string{}
	for i := range 40 {
		content[fmt.Sprintf("file%d", i)] = "zorp"
	}
	w, _ := filesOf(t, content)
	w.wait("tree", func() bool { return len(w.rows()) > 0 })
	inView := func(name string) bool {
		row, there := w.filesTab().tree.RowBounds(nodeID(name))
		list, _ := w.ui.Bounds("files-list")
		return there && row.Y >= list.Y && row.Y+row.H <= list.Y+list.H
	}
	low := ""
	for i := range 40 {
		if name := fmt.Sprintf("file%d", i); inView(name) {
			low = name
		}
	}
	w.pressRow(low)
	w.wait("file", func() bool { return !w.widget("files-file").Hidden })
	w.wait("row of "+low, func() bool { return inView(low) })
	w.click("files-close")
	if err := w.ui.SetTabsValue("panel-tabs", "Changes"); err != nil {
		t.Fatal(err)
	}
	w.openInFiles("file39")
	w.wait("row of file39", func() bool { return !w.widget("files-file").Hidden && inView("file39") })
	w.noProblems()
}

func TestSelectionComesBack(t *testing.T) {
	w, _ := filesOf(t, map[string]string{"dir/file": "zorp", "other": ""})
	w.hasRows("tree", "dir", "other")
	w.pickRow("dir")
	w.hasRows("folder", "dir", " file", "other")
	w.pressRow("dir/file")
	v := w.filesTab()
	w.wait("text", w.shows("zorp"))
	w.turnFolder("dir", false)
	w.hasRows("closed folder", "dir", "other")
	v.draw()
	v.keepInView()
	w.hasRows("closed folder", "dir", "other")
	w.turnFolder("dir", true)
	w.hasRows("folder", "dir", " file", "other")
	if selected := v.tree.State().Selected; selected != nodeID("dir/file") {
		t.Errorf("%q is selected, not the open file", selected)
	}
	w.noProblems()
}

func TestFolderClosedWhileItsFileLoads(t *testing.T) {
	w, _ := filesOf(t, map[string]string{"dir/file": "zorp", "other": ""})
	w.hasRows("tree", "dir", "other")
	w.pickRow("dir")
	w.hasRows("folder", "dir", " file", "other")
	v := w.filesTab()
	if err := v.tree.Select(nodeID("dir/file")); err != nil {
		t.Fatal(err)
	}
	v.open("dir/file")
	w.turnFolder("dir", false)
	w.wait("text", w.shows("zorp"))
	w.layout()
	w.hasRows("closed folder", "dir", "other")
	w.noProblems()
}

func TestFileClosedWhileItLoads(t *testing.T) {
	w, _ := filesOf(t, map[string]string{"a": "zorp", "b": ""})
	w.hasRows("tree", "a", "b")
	v := w.filesTab()
	v.open("a")
	v.closeFile()
	v.goTo("a")
	v.closeFile()
	w.pickRow("b")
	w.wait("other file", w.shows("This file is empty."))
	if v.at != "b" || strings.Contains(w.text(), "zorp") {
		t.Errorf("%q is open:\n%s", v.at, w.text())
	}
	w.noProblems()
}

func TestOpenAFileWithAnotherSpelling(t *testing.T) {
	w, session := filesOf(t, map[string]string{"cafe\u0301/File": "zorp"})
	w.hasRows("tree", "cafe\u0301")
	opened := false
	for _, name := range []string{"caf\u00e9/File", "cafe\u0301/file"} {
		if _, err := os.Lstat(filepath.Join(session.Workspace(), filepath.FromSlash(name))); err != nil {
			continue
		}
		opened = true
		w.click("panel-tabs::tab:Changes")
		w.openInFiles(name)
		w.wait("text", w.shows("zorp"))
		w.hasRows("opened folder", "cafe\u0301", " File")
		if selected := w.filesTab().tree.State().Selected; selected != nodeID("cafe\u0301/File") {
			t.Errorf("%q: %s is selected", name, selected)
		}
		w.click("files-close")
	}
	if !opened {
		t.Skip("this file system knows only one spelling")
	}
	w.noProblems()
}

func TestTreeRows(t *testing.T) {
	v := newFilesTab(nil)
	v.opened["bad\xff"] = true
	v.listed = map[string]files.Folder{
		".": {Path: ".", Left: 12, Entries: []files.Entry{
			{Name: "bad\xff", Path: "bad\xff", Folder: true}, {Name: `bad\xff`, Path: `bad\xff`}, {Name: "Same", Path: "Same"}, {Name: "same", Path: "same"},
			{Name: "up", Path: "up", Link: "../x\n", Blocked: files.ErrOutside}, {Name: "off", Path: "off", Link: "zorp", Blocked: files.ErrBroken},
		}},
		"bad\xff": {Path: "bad\xff", Err: os.ErrPermission},
	}
	nodes := v.nodes(nil, ".")
	tree := []string{}
	for _, node := range nodes {
		tree = append(tree, node.Text+node.Detail)
		if name := nodePath(node.ID); !node.Disabled && nodeID(name) != node.ID {
			t.Errorf("the path of %s is %q", node.ID, name)
		}
	}
	want := []string{
		`"bad\xff"`, "The system does not let muxon read this folder.", `bad\xff`, "Same", "same",
		`up→ "../x\n" · outside the project`, "off→ zorp · missing", "12 more are not shown",
	}
	if !slices.Equal(tree, want) {
		t.Errorf("rows %q, want %q", tree, want)
	}
	ui := fluidui.NewUI()
	if _, err := ui.AddTreeView(fluidui.TreeViewOptions{ID: "tree", Nodes: nodes}); err != nil {
		t.Errorf("the tree refuses the rows: %v", err)
	}
}

func TestRevealed(t *testing.T) {
	t.Setenv("ZORP", "elsewhere")
	root := filepath.Join(t.TempDir(), "project")
	for _, name := range []string{"file.txt", "$ZORP", "plain/x$ZORP", "zorp.app/in", "plain/v1.2/x"} {
		write(t, root, name, "")
	}
	for name, want := range map[string]string{
		"file.txt": "file.txt", "zorp.app/in": "zorp.app/in", "gone": ".", "plain/gone": "plain", "gone/gone": ".",
		"zorp.app/gone": ".", "zorp.app": ".", "plain/v1.2/gone": "plain", "$ZORP": ".", "plain/x$ZORP": "plain",
	} {
		if got := revealed(filepath.Join(root, filepath.FromSlash(name))); got != filepath.Join(root, filepath.FromSlash(want)) {
			t.Errorf("revealed(%s) = %s, want %s", name, got, want)
		}
	}
	program := filepath.Join(root, "zorp.app")
	if got := revealed(filepath.Join(program, "gone")); strings.HasPrefix(got, program) {
		t.Errorf("the folder of a program would be opened: %s", got)
	}
	if runtime.GOOS != "windows" {
		if err := os.Symlink("zorp.app", filepath.Join(root, "link")); err != nil {
			t.Fatal(err)
		}
		if got := revealed(filepath.Join(root, "link")); got != root {
			t.Errorf("a link to a program: %s", got)
		}
	}
}

func TestLargeProject(t *testing.T) {
	content := map[string]string{"wide": strings.Repeat("zorp ", 1<<17), "tall": strings.Repeat("line\n", 50000)}
	for i := range 6000 {
		content[fmt.Sprintf("many/f%d", i)] = ""
	}
	w, _ := filesOf(t, content)
	w.hasRows("tree", "many", "tall", "wide")
	w.pickRow("wide")
	w.wait("long line", w.shows("1 line is longer than"))
	w.pickRow("tall")
	w.wait("many lines", w.shows("Only the first 10000 of 50000 lines"))
	w.pickRow("many")
	w.wait("folder", func() bool { return len(w.filesTab().rows) > 5000 })
	if err := w.ui.ScrollTo("files-tree", 0, 1e9); err != nil {
		t.Fatal(err)
	}
	w.layout()
	if rows := w.rows(); !slices.Contains(rows, " 1000 more are not shown") {
		t.Errorf("the end of the folder: %q", rows)
	}
	w.noProblems()
}
