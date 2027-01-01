package session_test

import (
	"errors"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

// put writes files, by their path in root.
func put(t *testing.T, root string, names ...string) {
	t.Helper()
	for _, name := range names {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o700), os.WriteFile(path, []byte(name), 0o600)); err != nil {
			t.Fatal(err)
		}
	}
}

// files returns everything in root except what git keeps, with the content of files and
// the targets of links.
func files(t *testing.T, root string) map[string]string {
	t.Helper()
	found := map[string]string{}
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		name, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		name = filepath.ToSlash(name)
		switch {
		case name == ".git" || name == ".muxon/shadow":
			return filepath.SkipDir
		case d.IsDir():
			found[name+"/"] = ""
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			found[name], err = os.Readlink(path)
			return err
		default:
			b, err := os.ReadFile(path)
			found[name] = string(b)
			return err
		}
	})
	if err != nil {
		t.Fatal(err)
	}
	return found
}

func wantFiles(t *testing.T, root string, want map[string]string) {
	t.Helper()
	if got := files(t, root); !maps.Equal(got, want) {
		t.Errorf("%s has\n%q\nwant\n%q", root, got, want)
	}
}

func symlink(t *testing.T, target, link string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(link), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skipf("symlinks unavailable: %v", err)
	}
}

func shadowRefs(t *testing.T, root string) int {
	t.Helper()
	return len(strings.Fields(specGit(t, root, "--git-dir", checkpoint.ShadowDir(root), "for-each-ref", "--format=%(refname)")))
}

func TestDeleteRefusesWhatIsNotAnID(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "project")
	put(t, root, "a.zz", ".muxon/index/repomap.json", ".muxon/sessions/keep/trace.jsonl", ".muxon/sessions/a/b/trace.jsonl")
	want := files(t, filepath.Dir(root))
	for _, id := range []string{"", ".", "..", "/", "a/b", `a\b`, "a/", "../sessions/keep", "../../a.zz", root, "keep\x00", "./keep"} {
		if err := session.Delete(t.Context(), root, id); !errors.Is(err, session.ErrID) {
			t.Errorf("Delete(%q) = %v", id, err)
		}
	}
	wantFiles(t, filepath.Dir(root), want)
	for _, id := range []string{session.NewID(), "zorp", "a b", "...", "*", "é"} {
		if err := session.CheckID(id); err != nil && runtime.GOOS != "windows" {
			t.Errorf("CheckID(%q) = %v", id, err)
		}
	}
}

func TestDeleteOnlyWhatTheSessionHas(t *testing.T) {
	t.Parallel()
	const id = "s1"
	others := []string{"s10", "S2", "[s]1", "*"}
	for _, pack := range []bool{false, true} {
		root := specRepo(t)
		put(t, root, "a.zz", "s1/a.zz", ".muxon/index/repomap.json")
		var start []string
		for _, session := range append([]string{id}, others...) {
			if runtime.GOOS == "windows" && strings.Contains(session, "*") {
				continue
			}
			if err := checkpoint.New(root, session).Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			put(t, root, ".muxon/sessions/"+session+"/trace.jsonl")
			start = append(start, session)
		}
		for _, ref := range []string{"s1/base", "s1/cp-1", "s10/base", "../s1", "../../heads/s1"} {
			specGit(t, root, "update-ref", strings.Replace(specRef(ref), "muxon/../", "", 1), "HEAD")
		}
		if pack {
			specGit(t, root, "pack-refs", "--all")
			specGit(t, root, "--git-dir", checkpoint.ShadowDir(root), "pack-refs", "--all")
		}
		want := files(t, root)
		maps.DeleteFunc(want, func(name, _ string) bool { return strings.HasPrefix(name, ".muxon/sessions/s1/") })
		refs := strings.Split(specGit(t, root, "for-each-ref", "--format=%(refname)"), "\n")

		for range 2 {
			if err := session.Delete(t.Context(), root, id); err != nil {
				t.Fatal(err)
			}
			wantFiles(t, root, want)
			if got := shadowRefs(t, root); got != len(start)-1 {
				t.Errorf("packed %t: %d snapshots are kept, want %d", pack, got, len(start)-1)
			}
			left := specGit(t, root, "for-each-ref", "--format=%(refname)")
			if got := len(strings.Split(left, "\n")); got != len(refs)-2 || strings.Contains(left, "sessions/s1/") || !strings.Contains(left, "refs/heads/s1") {
				t.Errorf("packed %t: the project has the refs\n%s", pack, left)
			}
		}
		put(t, root, "new.zz")
		if changes, err := checkpoint.New(root, "s10").Changes(t.Context()); err != nil || changes.Incomplete != "" || len(changes.Files) != 1 {
			t.Errorf("the changes of another session = %+v, %v", changes, err)
		}
	}
}

func TestDeleteFollowsNoLinks(t *testing.T) {
	t.Parallel()
	for _, link := range []string{".muxon", ".muxon/sessions", ".muxon/sessions/s1", ".muxon/shadow", ".muxon/shadow/git"} {
		t.Run(link, func(t *testing.T) {
			other, root := specRepo(t), specRepo(t)
			if err := checkpoint.New(other, "s1").Start(t.Context()); err != nil {
				t.Fatal(err)
			}
			put(t, other, ".muxon/sessions/s1/trace.jsonl")
			target := filepath.Join(root, filepath.FromSlash(link))
			symlink(t, filepath.Join(other, filepath.FromSlash(link)), target)
			theirs, ours := files(t, other), files(t, root)

			if err := session.Delete(t.Context(), root, "s1"); err == nil || !strings.Contains(err.Error(), target+" is a link") {
				t.Errorf("Delete() = %v", err)
			}
			wantFiles(t, other, theirs)
			wantFiles(t, root, ours)
			if got := shadowRefs(t, other); got != 1 {
				t.Errorf("the other project keeps %d snapshots", got)
			}

			if err := os.Remove(target); err != nil {
				t.Fatal(err)
			}
			if err := session.Delete(t.Context(), root, "s1"); err != nil {
				t.Errorf("without the link: %v", err)
			}
		})
	}
}

func TestDeleteThroughALinkToTheProject(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	outside := t.TempDir()
	put(t, outside, "a.zz")
	put(t, root, ".muxon/sessions/s1/trace.jsonl")
	symlink(t, outside, filepath.Join(root, ".muxon", "sessions", "s1", "snapshots", "out"))
	link := filepath.Join(t.TempDir(), "link")
	symlink(t, root, link)
	want := files(t, outside)
	if err := session.Delete(t.Context(), link, "s1"); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, root, map[string]string{"./": "", ".muxon/": "", ".muxon/sessions/": ""})
	wantFiles(t, outside, want)
}

func TestDeleteWhereCaseDoesNotCount(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	put(t, root, ".muxon/sessions/abc/trace.jsonl")
	want := files(t, root)
	if err := session.Delete(t.Context(), root, "ABC"); err != nil {
		t.Fatal(err)
	}
	wantFiles(t, root, want)
}

func TestDeleteFromAReadOnlyProject(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	put(t, root, ".muxon/sessions/s1/trace.jsonl", ".muxon/sessions/s1/snapshots/a")
	folder := filepath.Join(root, ".muxon", "sessions", "s1")
	mode := func(mode os.FileMode) {
		t.Helper()
		if err := errors.Join(os.Chmod(filepath.Join(folder, "snapshots"), mode), os.Chmod(folder, mode)); err != nil {
			t.Fatal(err)
		}
	}
	mode(0o500)
	t.Cleanup(func() { _ = os.Chmod(folder, 0o700) })
	if os.WriteFile(filepath.Join(folder, "probe"), nil, 0o600) == nil {
		t.Skip("this user can write to a folder that is read-only")
	}
	if err := session.Delete(t.Context(), root, "s1"); !errors.Is(err, fs.ErrPermission) || !strings.Contains(err.Error(), folder) {
		t.Errorf("Delete() = %v", err)
	}
	mode(0o700)
	if err := session.Delete(t.Context(), root, "s1"); err != nil {
		t.Errorf("the second try: %v", err)
	}
	wantFiles(t, root, map[string]string{"./": "", ".muxon/": "", ".muxon/sessions/": ""})
}

func TestDeleteWithoutGit(t *testing.T) {
	path := os.Getenv("PATH")
	for _, tt := range []struct {
		name  string
		setup func(root string)
		left  string
	}{
		{"never had git", func(root string) { put(t, root, ".git/HEAD", ".muxon/shadow/git/zorp") }, ""},
		{"a snapshot", func(root string) {
			if err := checkpoint.New(root, "s1").Start(t.Context()); err != nil {
				t.Fatal(err)
			}
		}, "snapshot of the project"},
		{"a snapshot of an older muxon", func(root string) {
			specGit(t, root, "init", "-q")
			specGit(t, root, "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-q", "--allow-empty", "-m", "start")
			specGit(t, root, "update-ref", specRef("s1/base"), "HEAD")
		}, "snapshots of an older muxon"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root, ".muxon/sessions/s1/trace.jsonl")
			tt.setup(root)
			t.Setenv("PATH", t.TempDir())
			err := session.Delete(t.Context(), root, "s1")
			if tt.left == "" && err != nil || tt.left != "" && (!errors.Is(err, exec.ErrNotFound) || !strings.Contains(err.Error(), tt.left)) {
				t.Errorf("Delete() = %v", err)
			}
			if _, err := os.Stat(filepath.Join(root, ".muxon", "sessions", "s1")); !errors.Is(err, fs.ErrNotExist) {
				t.Errorf("the folder of the session is left: %v", err)
			}
			t.Setenv("PATH", path)
			if err := session.Delete(t.Context(), root, "s1"); err != nil && tt.left != "" {
				t.Errorf("with git: %v", err)
			}
		})
	}
}

func TestDeleteWithoutTheProject(t *testing.T) {
	t.Parallel()
	root := filepath.Join(t.TempDir(), "gone")
	if err := session.Delete(t.Context(), root, "s1"); !errors.Is(err, fs.ErrNotExist) || !strings.Contains(err.Error(), root) {
		t.Errorf("Delete() = %v", err)
	}
}
