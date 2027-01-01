package session_test

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

func TestSavedPicture(t *testing.T) {
	t.Parallel()
	root := specRepo(t)
	saved := map[string]string{}
	for _, content := range []string{"one", "two", "three"} {
		name, err := session.SavePicture(root, "s1", []byte(content))
		if err != nil {
			t.Fatal(err)
		}
		if !regexp.MustCompile(`^\.muxon/sessions/s1/screenshots/[-0-9.]+\.png$`).MatchString(name) || saved[name] != "" {
			t.Errorf("the picture is at %q, after %q", name, saved)
		}
		saved[name] = content
	}
	for name, content := range saved {
		got, err := session.ReadPicture(root, name)
		if err != nil || string(got) != content {
			t.Errorf("ReadPicture(%s) = %q, %v", name, got, err)
		}
		for path, want := range map[string]fs.FileMode{name: 0o600, filepath.Dir(name): 0o700} {
			info, err := os.Stat(filepath.Join(root, path))
			if err != nil {
				t.Fatal(err)
			}
			if got := info.Mode().Perm(); got != want && runtime.GOOS != "windows" {
				t.Errorf("%s has the rights %s, want %s", path, got, want)
			}
		}
	}
	if status := specGit(t, root, "status", "--porcelain", "--untracked-files=all"); status != "" {
		t.Errorf("git sees the pictures:\n%s", status)
	}
	if err := checkpoint.New(root, "s2").Start(t.Context()); err != nil {
		t.Fatal(err)
	}
	if _, err := session.SavePicture(root, "s1", []byte("four")); err != nil {
		t.Fatal(err)
	}
	if changes, err := checkpoint.New(root, "s2").Changes(t.Context()); err != nil || len(changes.Files) != 0 {
		t.Errorf("the pictures count as changes: %+v, %v", changes, err)
	}
	if err := session.Delete(t.Context(), root, "s1"); err != nil {
		t.Fatal(err)
	}
	for name := range saved {
		if _, err := session.ReadPicture(root, name); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("after deleting the session, ReadPicture(%s) = %v", name, err)
		}
	}
}

func TestPicturesStayInTheWorkspace(t *testing.T) {
	t.Parallel()
	other, root := t.TempDir(), t.TempDir()
	put(t, other, "secret.png")
	put(t, root, "folder/a.png")
	if err := os.WriteFile(filepath.Join(root, "large.png"), make([]byte, 9<<20), 0o600); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(other, "secret.png"), filepath.Join(root, "link.png"))
	for _, name := range []string{"link.png", "../" + filepath.Base(other) + "/secret.png", filepath.Join(other, "secret.png"), "folder", "large.png", "", "gone.png"} {
		if got, err := session.ReadPicture(root, name); err == nil {
			t.Errorf("ReadPicture(%q) = %q", name, got)
		}
	}
	for _, id := range []string{"", "..", "a/b"} {
		if _, err := session.SavePicture(root, id, nil); !errors.Is(err, session.ErrID) {
			t.Errorf("SavePicture(%q) = %v", id, err)
		}
	}
	if _, err := session.SavePicture(root, "s1", make([]byte, 9<<20)); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a huge picture: %v", err)
	}
	symlink(t, other, filepath.Join(root, ".muxon"))
	if name, err := session.SavePicture(root, "s1", []byte("x")); err == nil {
		t.Errorf("a picture was saved through a link at %s", name)
	}
	wantFiles(t, other, map[string]string{"./": "", "secret.png": "secret.png"})
}
