package security

import (
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestTrustAddList(t *testing.T) {
	home := t.TempDir()
	t.Setenv("MUXON_HOME", home)
	dir := filepath.Join(home, "proj")
	if err := UpdateTrust(func(s *TrustStore) { s.AddRoot(dir) }); err != nil {
		t.Fatal(err)
	}
	if !IsTrustedRoot(dir) {
		t.Fatal("expected trusted")
	}
}

func TestTrustByAnotherName(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	folder := filepath.Join(t.TempDir(), "zorp")
	other := filepath.Join(t.TempDir(), "other")
	for _, dir := range []string{filepath.Join(folder, "inside"), other} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(folder, link); err != nil {
		t.Skip("no links here:", err)
	}
	for added, asked := range map[string]string{folder: link, link: folder} {
		if err := UpdateTrust(func(s *TrustStore) { s.AddRoot(added) }); err != nil {
			t.Fatal(err)
		}
		if !IsTrustedRoot(asked) || !IsTrustedRoot(filepath.Join(asked, "inside")) {
			t.Errorf("%s is not trusted, but %s is", asked, added)
		}
		if IsTrustedRoot(other) || IsTrustedRoot(filepath.Dir(asked)) {
			t.Error("a folder that nobody trusts is trusted")
		}
		if err := UpdateTrust(func(s *TrustStore) { s.RemoveRoot(asked) }); err != nil {
			t.Fatal(err)
		}
		if IsTrustedRoot(added) {
			t.Errorf("%s is trusted after %s was removed", added, asked)
		}
	}
}

func TestTrustAtTheSameTime(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	const sessions = 50
	var all sync.WaitGroup
	for i := range sessions {
		all.Go(func() {
			root := filepath.Join("zorp", fmt.Sprint(i))
			if err := UpdateTrust(func(s *TrustStore) { s.AddRoot(root) }); err != nil {
				t.Errorf("UpdateTrust(%s) = %v", root, err)
			}
			if _, err := LoadTrust(); err != nil {
				t.Errorf("LoadTrust() = %v", err)
			}
			if !IsTrustedRoot(root) {
				t.Errorf("%s is not trusted after it was saved", root)
			}
		})
	}
	all.Wait()
	if s, err := LoadTrust(); err != nil || len(s.Roots) != sessions {
		t.Errorf("%d folders are trusted, %v, want %d", len(s.Roots), err, sessions)
	}
}
