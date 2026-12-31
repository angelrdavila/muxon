package mockup

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func put(t *testing.T, root, name, content string) string {
	t.Helper()
	file := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func digest(t *testing.T, root, name string) string {
	t.Helper()
	got, err := Digest(root, name)
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestCopyMakesMockupsTheSame(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	page := put(t, from, Dir+"/zorp/index.html", "one")
	put(t, from, Dir+"/zorp/img/a.png", "picture")
	old := time.Date(2020, 1, 2, 3, 4, 5, 0, time.UTC)
	if err := os.Chtimes(page, old, old); err != nil {
		t.Fatal(err)
	}
	if digest(t, to, "zorp") != "" {
		t.Error("a missing mock-up has a digest")
	}
	if err := Copy(from, "zorp", to, "zorp"); err != nil {
		t.Fatal(err)
	}
	if got := digest(t, to, "zorp"); got == "" || got != digest(t, from, "zorp") {
		t.Errorf("the digest of the copy = %q", got)
	}
	info, err := os.Stat(filepath.Join(to, filepath.FromSlash(Dir), "zorp", "index.html"))
	if err != nil || !info.ModTime().Equal(old) {
		t.Errorf("the copy is from %v, %v, want %v", info.ModTime(), err, old)
	}
	if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(IgnoreFile))); err != nil {
		t.Errorf("git sees the copy: %v", err)
	}

	put(t, to, Dir+"/zorp/extra/gone.css", "gone")
	put(t, from, Dir+"/zorp/index.html", "two")
	if digest(t, to, "zorp") == digest(t, from, "zorp") {
		t.Error("a change does not change the digest")
	}
	if err := Copy(from, "zorp", to, "quux"); err != nil {
		t.Fatal(err)
	}
	if err := Copy(from, "zorp", to, "zorp"); err != nil {
		t.Fatal(err)
	}
	if want := digest(t, from, "zorp"); digest(t, to, "zorp") != want || digest(t, to, "quux") != want {
		t.Error("the copies are not the same as the original")
	}
	if names, err := Names(to); err != nil || !slices.Equal(names, []string{"quux", "zorp"}) {
		t.Errorf("Names() = %q, %v", names, err)
	}

	if err := Remove(from, "zorp"); err != nil {
		t.Fatal(err)
	}
	if err := Copy(from, "zorp", to, "zorp"); err != nil {
		t.Fatal(err)
	}
	if names, err := Names(to); err != nil || !slices.Equal(names, []string{"quux"}) {
		t.Errorf("after the original is gone, Names() = %q, %v", names, err)
	}
}

func TestMark(t *testing.T) {
	root := t.TempDir()
	if got := Mark(root); got != "" {
		t.Errorf("Mark() of a new workspace = %q", got)
	}
	put(t, root, IgnoreFile, "*\r\n!zorp")
	for _, want := range []string{"one", "two"} {
		if err := SetMark(root, want); err != nil {
			t.Fatal(err)
		}
		if got := Mark(root); got != want {
			t.Errorf("Mark() = %q, want %q", got, want)
		}
	}
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(IgnoreFile)))
	if err != nil || string(text) != "*\n!zorp\n"+markPrefix+"two\n" {
		t.Errorf("the file = %q, %v", text, err)
	}
	if names, err := Names(root); err != nil || len(names) > 0 {
		t.Errorf("Names() = %q, %v", names, err)
	}
}

func TestCopyOfASingleFile(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	put(t, from, Dir+"/zorp.html", "one")
	if err := Copy(from, "zorp.html", to, "zorp.html"); err != nil {
		t.Fatal(err)
	}
	if got := Page(to, "zorp.html"); got != Dir+"/zorp.html" {
		t.Errorf("Page() = %q", got)
	}
}

func TestPage(t *testing.T) {
	root := t.TempDir()
	put(t, root, Dir+"/both/a.html", "")
	put(t, root, Dir+"/both/index.html", "")
	put(t, root, Dir+"/other/b/start.htm", "")
	put(t, root, Dir+"/none/style.css", "")
	for name, want := range map[string]string{"both": "both/index.html", "other": "other/b/start.htm", "none": "", "gone": ""} {
		if want != "" {
			want = Dir + "/" + want
		}
		if got := Page(root, name); got != want {
			t.Errorf("Page(%q) = %q, want %q", name, got, want)
		}
	}
}

func TestCopyStaysInItsFolder(t *testing.T) {
	from, to, outside := t.TempDir(), t.TempDir(), t.TempDir()
	put(t, outside, "secret.txt", "secret")
	put(t, from, Dir+"/zorp/index.html", "one")
	if err := os.Symlink(filepath.Join(outside, "secret.txt"), filepath.Join(from, filepath.FromSlash(Dir), "zorp", "link.txt")); err != nil {
		t.Skipf("no links here: %v", err)
	}
	if err := Copy(from, "zorp", to, "zorp"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(to, filepath.FromSlash(Dir), "zorp", "link.txt")); !errors.Is(err, fs.ErrNotExist) {
		t.Errorf("the link was copied: %v", err)
	}

	bad := t.TempDir()
	if err := errors.Join(os.Mkdir(filepath.Join(bad, ".muxon"), 0o755), os.Symlink(outside, filepath.Join(bad, filepath.FromSlash(Dir)))); err != nil {
		t.Fatal(err)
	}
	for what, err := range map[string]error{"Copy": Copy(from, "zorp", bad, "zorp"), "Remove": Remove(bad, "secret.txt")} {
		if !errors.Is(err, ErrElsewhere) {
			t.Errorf("%s through a link = %v", what, err)
		}
	}
	if entries, err := os.ReadDir(outside); err != nil || len(entries) != 1 {
		t.Errorf("the folder outside has %v, %v", entries, err)
	}
}

func TestCopyRefusesWhatIsTooLarge(t *testing.T) {
	from, to := t.TempDir(), t.TempDir()
	for i := range maxFiles + 1 {
		put(t, from, Dir+"/zorp/"+strings.Repeat("a", i/200+1)+string(rune('A'+i%26))+strings.Repeat("b", i%200+1), "")
	}
	var tooLarge *TooLargeError
	if err := Copy(from, "zorp", to, "zorp"); !errors.As(err, &tooLarge) || tooLarge.Name != "zorp" {
		t.Errorf("Copy() = %v", err)
	}
}
