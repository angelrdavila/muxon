package recent

import (
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func list(t *testing.T) []string {
	t.Helper()
	folders, err := Projects()
	if err != nil {
		t.Fatal(err)
	}
	return folders
}

func add(t *testing.T, folders ...string) {
	t.Helper()
	for _, folder := range folders {
		if err := Add(folder); err != nil {
			t.Fatal(err)
		}
	}
}

func TestProjects(t *testing.T) {
	home := filepath.Join(t.TempDir(), "new", "home")
	t.Setenv("MUXON_HOME", home)
	if got := list(t); len(got) != 0 {
		t.Errorf("at the start: %v", got)
	}
	real := t.TempDir()
	add(t, "a", real, "b", filepath.Join(real, "."), "a")
	if got, want := list(t), []string{"a", real, "b"}; !slices.Equal(got, want) {
		t.Errorf("after opening: %v, want %v", got, want)
	}
	if err := Remove(real); err != nil {
		t.Fatal(err)
	}
	if got, want := list(t), []string{"a", "b"}; !slices.Equal(got, want) {
		t.Errorf("after removing: %v, want %v", got, want)
	}
	for i := range 30 {
		add(t, strconv.Itoa(i))
	}
	if got := list(t); len(got) != most || got[0] != "a" || got[len(got)-1] != "29" {
		t.Errorf("after many: %v", got)
	}
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 {
		t.Errorf("files left behind: %v, %v", entries, err)
	}
}

func TestPathsOfTheProjects(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	real := filepath.Join(t.TempDir(), "a project with a long name")
	if err := os.Mkdir(real, 0o700); err != nil {
		t.Fatal(err)
	}
	link := testutil.OtherName(t, real)
	resolved, err := filepath.EvalSymlinks(real)
	if err != nil {
		t.Fatal(err)
	}
	saved := func() map[string]string {
		f, err := read()
		if err != nil {
			t.Fatal(err)
		}
		return f.Paths
	}
	add(t, link)
	if got := saved()[link]; got != resolved {
		t.Errorf("after opening: %q, want %q", got, resolved)
	}
	content, err := json.Marshal(file{Projects: []string{link}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, fileName), content, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Learn(); err != nil {
		t.Fatal(err)
	}
	if got := saved()[link]; got != resolved {
		t.Errorf("a list without paths, after a look: %q, want %q", got, resolved)
	}
	if err := Remove(link); err != nil {
		t.Fatal(err)
	}
	if got := saved(); len(got) != 0 {
		t.Errorf("after removing: %q", got)
	}
}

func TestPathFromTheLastStart(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	gone := filepath.Join(t.TempDir(), "gone")
	content, err := json.Marshal(file{Projects: []string{gone}, Paths: map[string]string{gone: gone + "-resolved"}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, fileName), content, 0o600); err != nil {
		t.Fatal(err)
	}
	list(t)
	if got := reach.Resolved(gone); got != gone+"-resolved" {
		t.Errorf("Resolved() = %s", got)
	}
}

func collapse(t *testing.T, folder string, collapsed bool) {
	t.Helper()
	if err := SetCollapsed(folder, collapsed); err != nil {
		t.Fatal(err)
	}
}

func TestCollapsed(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	expect := func(when string, projects, collapsed []string) {
		t.Helper()
		got, err := Collapsed()
		if err != nil || !slices.Equal(got, collapsed) || !slices.Equal(list(t), projects) {
			t.Errorf("%s: projects %q, collapsed %q, %v; want %q and %q", when, list(t), got, err, projects, collapsed)
		}
	}
	expect("at the start", nil, nil)
	folder := t.TempDir()
	add(t, "a", "b", folder)
	expect("after opening", []string{"a", "b", folder}, nil)
	collapse(t, "a", true)
	collapse(t, folder, true)
	collapse(t, folder, true)
	expect("after collapsing two", []string{"a", "b", folder}, []string{"a", folder})
	collapse(t, "a", false)
	collapse(t, "b", false)
	expect("after expanding one", []string{"a", "b", folder}, []string{folder})
	add(t, "b")
	expect("after opening another one", []string{"a", "b", folder}, []string{folder})
	collapse(t, "b", true)
	add(t, "b")
	expect("after opening it again", []string{"a", "b", folder}, []string{folder})
	alias := folder + string(filepath.Separator) + "."
	add(t, alias)
	expect("after opening it by another name", []string{"a", "b", folder}, nil)

	collapse(t, "a", true)
	collapse(t, "b", true)
	if err := Remove("a"); err != nil {
		t.Fatal(err)
	}
	add(t, "a")
	expect("after removing one and adding it again", []string{"b", folder, "a"}, []string{"b"})
	collapse(t, "never opened", true)
	if err := Remove("b"); err != nil {
		t.Fatal(err)
	}
	expect("after removing the collapsed project", []string{folder, "a"}, nil)
	raw, err := os.ReadFile(filepath.Join(home, fileName))
	if err != nil || strings.Contains(string(raw), "collapsed") {
		t.Errorf("the file still has collapsed projects that are not in the list: %s, %v", raw, err)
	}
}

func TestMove(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	folder := t.TempDir()
	add(t, folder, "b", "c")
	move := func(when, folder string, to int, want []string) {
		t.Helper()
		if err := Move(folder, to); err != nil {
			t.Fatal(err)
		}
		if got := list(t); !slices.Equal(got, want) {
			t.Errorf("%s: %v, want %v", when, got, want)
		}
	}
	move("down", folder, 2, []string{"b", "c", folder})
	move("up by another name", folder+string(filepath.Separator)+".", 0, []string{folder, "b", "c"})
	move("to the middle", "c", 1, []string{folder, "c", "b"})
	move("past the end", folder, 99, []string{"c", "b", folder})
	move("to a negative place", "c", -1, []string{"c", "b", folder})
	move("a folder that is not listed", "gone", 0, []string{"c", "b", folder})
}

func TestOpeningKeepsTheOrder(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	add(t, "a", "b", "c")
	add(t, "c", "a", "b")
	if got, want := list(t), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("after opening them again: %v, want %v", got, want)
	}
}

func TestCollapseWhileOthersAreAdded(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	add(t, "a")
	var work sync.WaitGroup
	for i := range 10 {
		work.Go(func() { add(t, strconv.Itoa(i)) })
		work.Go(func() { collapse(t, "a", true) })
	}
	work.Wait()
	if got := list(t); len(got) != 11 {
		t.Errorf("%d projects are left of 11: %v", len(got), got)
	}
	if got, err := Collapsed(); err != nil || !slices.Equal(got, []string{"a"}) {
		t.Errorf("collapsed: %v, %v", got, err)
	}
}

func TestPanelAndProjectsKeepEachOther(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	if got, err := LastPanel(); err != nil || got != (Panel{}) {
		t.Errorf("at the start: %+v, %v", got, err)
	}
	add(t, "a", "b")
	want := Panel{Open: true, Width: 512.5}
	if err := SavePanel(want); err != nil {
		t.Fatal(err)
	}
	add(t, "c")
	if err := Remove("a"); err != nil {
		t.Fatal(err)
	}
	if got, err := LastPanel(); err != nil || got != want {
		t.Errorf("the panel is %+v, %v, want %+v", got, err, want)
	}
	if err := SavePanel(Panel{}); err != nil {
		t.Fatal(err)
	}
	if got, want := list(t), []string{"b", "c"}; !slices.Equal(got, want) {
		t.Errorf("projects: %v, want %v", got, want)
	}
}

func TestChangesAtTheSameTime(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	var work sync.WaitGroup
	for i := range 10 {
		work.Go(func() { add(t, strconv.Itoa(i)) })
		work.Go(func() {
			if err := SavePanel(Panel{Open: true}); err != nil {
				t.Error(err)
			}
		})
	}
	work.Wait()
	if got := list(t); len(got) != 10 {
		t.Errorf("%d projects are left of 10: %v", len(got), got)
	}
}

func TestDamagedFile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	if err := os.WriteFile(filepath.Join(home, fileName), []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Projects(); err == nil {
		t.Error("no error for a damaged file")
	}
	add(t, "a")
	if got := list(t); !slices.Equal(got, []string{"a"}) {
		t.Errorf("after a damaged file: %v", got)
	}
}

func TestReadWhileItIsSaved(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	add(t, "a")
	var saving sync.WaitGroup
	for range 4 {
		saving.Go(func() {
			for i := range 50 {
				if err := SavePanel(Panel{Open: true, Width: float64(i)}); err != nil {
					t.Errorf("save: %v", err)
				}
			}
		})
	}
	for range 400 {
		if got := list(t); !slices.Equal(got, []string{"a"}) {
			t.Fatalf("while it is saved: %v", got)
		}
	}
	saving.Wait()
}
