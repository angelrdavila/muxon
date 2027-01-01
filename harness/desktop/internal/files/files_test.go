package files

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// project makes a folder with files. A name that ends in a slash is an empty folder.
func project(t *testing.T, content map[string]string) (Project, string) {
	t.Helper()
	root := t.TempDir()
	for name, text := range content {
		write(t, root, name, text)
	}
	return In(root), root
}

func write(t *testing.T, root, name, text string) {
	t.Helper()
	full := filepath.Join(root, filepath.FromSlash(name))
	folder := filepath.Dir(full)
	if strings.HasSuffix(name, "/") {
		folder = full
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	if folder == full {
		return
	}
	if err := os.WriteFile(full, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
}

func link(t *testing.T, root, target, name string) {
	t.Helper()
	if err := os.Symlink(filepath.FromSlash(target), filepath.Join(root, filepath.FromSlash(name))); err != nil {
		if runtime.GOOS == "windows" {
			t.Skipf("this Windows does not allow links: %v", err)
		}
		t.Fatal(err)
	}
}

// read returns one folder of the project.
func read(t *testing.T, p Project, folder string) Folder {
	t.Helper()
	found := p.Folders(context.Background(), []string{folder})
	if len(found) != 1 || found[0].Path != folder {
		t.Fatalf("Folders(%q) = %+v", folder, found)
	}
	return found[0]
}

func names(folder Folder) []string {
	var names []string
	for _, entry := range folder.Entries {
		names = append(names, entry.Name)
	}
	return names
}

func entry(t *testing.T, folder Folder, name string) Entry {
	t.Helper()
	i := slices.IndexFunc(folder.Entries, func(e Entry) bool { return e.Name == name })
	if i < 0 {
		t.Fatalf("no %q in %v", name, names(folder))
	}
	return folder.Entries[i]
}

func TestFoldersComeFirstInNaturalOrder(t *testing.T) {
	t.Parallel()
	p, _ := project(t, map[string]string{
		"file10.txt": "", "File2.txt": "", "file1.txt": "", "zorp/": "", "Alpha/x": "", "alpha2/": "", "alpha10/": "", ".hidden": "",
	})
	want := []string{"Alpha", "alpha2", "alpha10", "zorp", ".hidden", "file1.txt", "File2.txt", "file10.txt"}
	if got := names(read(t, p, ".")); !slices.Equal(got, want) {
		t.Errorf("the order is %q, want %q", got, want)
	}
	if got := read(t, p, "Alpha").Entries; len(got) != 1 || got[0].Path != "Alpha/x" || got[0].Folder {
		t.Errorf("in a folder: %+v", got)
	}
}

func TestCompareNames(t *testing.T) {
	t.Parallel()
	sorted := []string{
		"", "007", "7", "7a", "10", "99999999999999999999998", "99999999999999999999999", "A", "a", "a1", "a01b", "a1c", "a2", "a10",
		"B", "b", "z", "é", "日本", "\xff",
	}
	for i, a := range sorted {
		for j, b := range sorted {
			got := compareNames(a, b)
			if (got < 0) != (i < j) || (got > 0) != (i > j) {
				t.Errorf("compareNames(%q, %q) = %d", a, b, got)
			}
		}
	}
}

func TestIgnoredEntries(t *testing.T) {
	t.Parallel()
	p, _ := project(t, map[string]string{
		".gitignore": "*.log\nzorp-out/\n!kept.log\n", "a.log": "", "kept.log": "", "main.zorp": "",
		"zorp-out/deep/x": "", "sub/.gitignore": "/made\n", "sub/made/y": "", "sub/own": "", ".git/HEAD": "",
	})
	top, sub := read(t, p, "."), read(t, p, "sub")
	for name, want := range map[string]bool{".git": true, "zorp-out": true, "a.log": true, "kept.log": false, "main.zorp": false, "sub": false, ".gitignore": false} {
		if got := entry(t, top, name).Ignored; got != want {
			t.Errorf("%s: ignored = %t", name, got)
		}
	}
	if !entry(t, sub, "made").Ignored || entry(t, sub, "own").Ignored {
		t.Errorf("the rules of a folder below: %+v", sub.Entries)
	}
	for _, folder := range []string{"zorp-out", "zorp-out/deep", "sub/made"} {
		for _, entry := range read(t, p, folder).Entries {
			if !entry.Ignored {
				t.Errorf("%s is in an ignored folder", entry.Path)
			}
		}
	}
}

func TestExceptionsInAnIgnoredFolder(t *testing.T) {
	t.Parallel()
	p, _ := project(t, map[string]string{
		".gitignore": "zorp/*\n!zorp/kept\n!zorp/keep.txt\nall/*\n", "zorp/kept/x": "", "zorp/keep.txt": "", "zorp/made/keep.txt": "", "all/x": "", "all/deep/y": "",
	})
	for folder, wanted := range map[string]map[string]bool{
		".": {"zorp": false, "all": true}, "zorp": {"kept": false, "keep.txt": false, "made": true},
		"zorp/kept": {"x": false}, "zorp/made": {"keep.txt": true}, "all": {"x": true, "deep": true}, "all/deep": {"y": true},
	} {
		found := read(t, p, folder)
		for name, want := range wanted {
			if got := entry(t, found, name).Ignored; got != want {
				t.Errorf("%s in %s: ignored = %t", name, folder, got)
			}
		}
	}
}

func TestRulesThatAreNotUsed(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	write(t, outside, "rules", "a.txt\n")
	linked, root := project(t, map[string]string{"a.txt": "", ".git/x": ""})
	link(t, root, filepath.Join(outside, "rules"), ".gitignore")
	large, _ := project(t, map[string]string{"a.txt": "", ".git/x": "", ".gitignore": strings.Repeat("a.txt\n", maxRules/6+1)})
	for name, p := range map[string]Project{"a link out of the project": linked, "a very large file": large} {
		found := read(t, p, ".")
		if entry(t, found, "a.txt").Ignored || !entry(t, found, ".git").Ignored {
			t.Errorf("%s: %+v", name, found.Entries)
		}
	}
}

func TestLinks(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	write(t, outside, "secret", "zorp")
	p, root := project(t, map[string]string{"real/file": "inside", "real/deep/": "", "other/": ""})
	link(t, root, "real/file", "to-file")
	link(t, root, filepath.Join(root, "real"), "to-folder")
	link(t, root, outside, "out")
	link(t, root, filepath.Join(outside, "secret"), "out-file")
	link(t, root, "nowhere", "broken")
	link(t, root, "itself", "itself")
	link(t, root, "../..", "real/deep/up")
	link(t, root, "../other", "real/across")
	link(t, root, "../real", "other/back")

	top := read(t, p, ".")
	for name, want := range map[string]struct {
		folder  bool
		blocked error
	}{
		"to-file": {}, "to-folder": {folder: true}, "out": {blocked: ErrOutside}, "out-file": {blocked: ErrOutside},
		"broken": {blocked: ErrBroken}, "itself": {blocked: ErrBroken},
	} {
		got := entry(t, top, name)
		if got.Folder != want.folder || !errors.Is(got.Blocked, want.blocked) || got.Link == "" {
			t.Errorf("%s: %+v, want %+v", name, got, want)
		}
	}
	if got := entry(t, read(t, p, "real/deep"), "up"); !errors.Is(got.Blocked, ErrLoop) || got.Folder {
		t.Errorf("a link to a folder around it: %+v", got)
	}
	if got := entry(t, read(t, p, "real/across"), "back"); !errors.Is(got.Blocked, ErrLoop) || got.Folder {
		t.Errorf("two links that lead to each other: %+v", got)
	}
	if got := entry(t, read(t, p, "to-folder"), "file"); got.Path != "to-folder/file" {
		t.Errorf("through a link: %+v", got)
	}
	for name, want := range map[string]error{
		"to-file": nil, "to-folder/file": nil, "out-file": ErrOutside, "out/secret": ErrOutside, "broken": ErrBroken, "itself": ErrBroken,
		"../" + filepath.Base(outside) + "/secret": ErrOutside, "to-folder": ErrFolder, "real/gone": fs.ErrNotExist, "gone/gone": fs.ErrNotExist,
	} {
		file, err := p.File(name)
		if !errors.Is(err, want) || (err == nil) != (want == nil) || (err == nil && file.Text != "inside") {
			t.Errorf("File(%q) = %+v, %v; want %v", name, file, err, want)
		}
	}
	if got := read(t, p, "out"); !errors.Is(got.Err, ErrOutside) || len(got.Entries) > 0 {
		t.Errorf("a folder outside was listed: %+v", got)
	}
}

func TestLinksStopAtTheEdge(t *testing.T) {
	t.Parallel()
	outside := t.TempDir()
	write(t, outside, "locked/secret", "zorp")
	p, root := project(t, map[string]string{"a/file": "text"})
	name := filepath.Base(root)
	link(t, root, filepath.Join(outside, "locked", "secret"), "locked")
	link(t, root, "../"+name+"/a/file", "around")
	link(t, root, "a", "one")
	link(t, root, "one/../one/./file", "two")
	link(t, root, root+"-other/file", "beside")
	if err := os.Chmod(filepath.Join(outside, "locked"), 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(filepath.Join(outside, "locked"), 0o700) })
	for name, want := range map[string]error{"locked": ErrOutside, "around": ErrOutside, "beside": ErrOutside, "two": nil} {
		if got := entry(t, read(t, p, "."), name); !errors.Is(got.Blocked, want) || (want == nil) != (got.Blocked == nil) {
			t.Errorf("%s: %+v, want %v", name, got, want)
		}
		if _, err := p.File(name); !errors.Is(err, want) || (want == nil) != (err == nil) {
			t.Errorf("File(%q): %v, want %v", name, err, want)
		}
	}
	if _, err := p.File("one/gone"); !errors.Is(err, fs.ErrNotExist) || errors.Is(err, ErrBroken) {
		t.Errorf("a file that is gone from a linked folder: %v", err)
	}
}

func TestSpelled(t *testing.T) {
	t.Parallel()
	p, root := project(t, map[string]string{"Zorp/cafe\u0301/File": "text"})
	ctx := context.Background()
	for _, name := range []string{"Zorp/cafe\u0301/File", "gone/x", "Zorp/gone", "."} {
		if got := p.Spelled(ctx, name); got != name {
			t.Errorf("Spelled(%q) = %q", name, got)
		}
	}
	for _, name := range []string{"zorp/cafe\u0301/file", "Zorp/caf\u00e9/File"} {
		if _, err := os.Lstat(filepath.Join(root, filepath.FromSlash(name))); err != nil {
			t.Logf("this file system does not find %q: %v", name, err)
			continue
		}
		if got := p.Spelled(ctx, name); got != "Zorp/cafe\u0301/File" {
			t.Errorf("Spelled(%q) = %q", name, got)
		}
	}
}

// ending is a context that ends after some questions whether it has.
type ending struct {
	context.Context
	left int
}

func (e *ending) Err() error {
	if e.left--; e.left < 0 {
		return context.Canceled
	}
	return nil
}

func TestWorkEndsInsideAFolder(t *testing.T) {
	t.Parallel()
	content := map[string]string{}
	for i := range 200 {
		content[fmt.Sprint("many/f", i)] = ""
	}
	p, _ := project(t, content)
	for _, after := range []int{1, 50, 300} {
		ctx := &ending{Context: context.Background(), left: after}
		if found := p.Folders(ctx, []string{"many", "."}); len(found) != 0 || ctx.left < -10 {
			t.Errorf("ended after %d questions: %d folders, and %d more questions", after, len(found), -ctx.left)
		}
	}
}

func TestProjectThatIsALink(t *testing.T) {
	t.Parallel()
	_, root := project(t, map[string]string{"a/b": "text"})
	above := t.TempDir()
	link(t, above, root, "project")
	p := In(filepath.Join(above, "project"))
	if got := names(read(t, p, "a")); !slices.Equal(got, []string{"b"}) {
		t.Errorf("listed %q", got)
	}
	if file, err := p.File("a/b"); err != nil || file.Text != "text" {
		t.Errorf("read %+v, %v", file, err)
	}
}

func TestLargeFolder(t *testing.T) {
	t.Parallel()
	p, root := project(t, map[string]string{"many/zz-folder/": "", ".gitignore": "*7\n"})
	const more = 700
	for i := range maxEntries + more - 1 {
		file, err := os.Create(filepath.Join(root, "many", fmt.Sprint("f", i)))
		if err != nil {
			t.Fatal(err)
		}
		file.Close()
	}
	got := read(t, p, "many")
	if len(got.Entries) != maxEntries || got.Left != more || got.Err != nil {
		t.Fatalf("%d entries, %d left, %v", len(got.Entries), got.Left, got.Err)
	}
	if first, second := got.Entries[0].Name, got.Entries[1].Name; first != "zz-folder" || second != "f0" {
		t.Errorf("the first entries are %s and %s", first, second)
	}
	if last := got.Entries[maxEntries-1].Name; last != fmt.Sprint("f", maxEntries-2) {
		t.Errorf("the last entry is %s", last)
	}
	stopped, cancel := context.WithCancel(context.Background())
	cancel()
	if found := p.Folders(stopped, []string{"many"}); len(found) != 0 {
		t.Errorf("after the end of the work: %d folders", len(found))
	}
}

func TestMissingAndForbiddenFolders(t *testing.T) {
	t.Parallel()
	p, root := project(t, map[string]string{"closed/x": "", "file": "", "locked": "secret"})
	if got := read(t, p, "gone"); !errors.Is(got.Err, fs.ErrNotExist) {
		t.Errorf("a folder that is gone: %+v", got)
	}
	if got := read(t, p, "file"); got.Err == nil {
		t.Errorf("a file as a folder: %+v", got)
	}
	if got := read(t, In(filepath.Join(root, "gone")), "."); !errors.Is(got.Err, fs.ErrNotExist) {
		t.Errorf("a project that is gone: %+v", got)
	}
	if runtime.GOOS == "windows" || os.Geteuid() == 0 {
		t.Skip("this user may read everything")
	}
	for _, name := range []string{"closed", "locked"} {
		full := filepath.Join(root, name)
		if err := os.Chmod(full, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(full, 0o700) })
	}
	if got := read(t, p, "closed"); !errors.Is(got.Err, fs.ErrPermission) {
		t.Errorf("a folder without permission: %+v", got)
	}
	if _, err := p.File("locked"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a file without permission: %v", err)
	}
	if _, err := p.File("closed/x"); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("a file in a folder without permission: %v", err)
	}
}

// TestOddNames has no hidden character in the name of a program, because virus scanners
// take such a file for malware and remove it. A file system may keep a file under another name
// than it was given, so the names come from the folder.
func TestOddNames(t *testing.T) {
	t.Parallel()
	p, root := project(t, nil)
	for _, name := range []string{"line\nbreak", "bell\a", "\u202egnp.zorp", "bad\xff", "$HOME", "a\\b", "Same", "same", " space ", "[x]*?"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(name), 0o644); err != nil {
			t.Logf("this file system has no %q: %v", name, err)
		}
	}
	listed, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	var want []string
	for _, item := range listed {
		want = append(want, item.Name())
	}
	found := read(t, p, ".")
	if len(found.Entries) == 0 || found.Err != nil {
		t.Fatalf("found %+v", found)
	}
	got := names(found)
	slices.Sort(got)
	slices.Sort(want)
	if !slices.Equal(got, want) {
		t.Errorf("found %q, want %q", got, want)
	}
	for _, entry := range found.Entries {
		if _, err := p.File(entry.Path); err != nil {
			t.Errorf("File(%q): %v", entry.Path, err)
		}
	}
}
