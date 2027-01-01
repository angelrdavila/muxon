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

// TestTrustByAnotherPath reaches a trusted folder through a link, and the other way around.
func TestTrustByAnotherPath(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	base := t.TempDir()
	folder, link := filepath.Join(base, "zorp"), filepath.Join(base, "link")
	outside := filepath.Join(base, "zorp-other")
	for _, dir := range []string{filepath.Join(folder, "part"), outside} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(folder, link); err != nil {
		t.Skipf("no links here: %v", err)
	}
	for _, paths := range [][2]string{{folder, link}, {link, folder}} {
		added, other := paths[0], paths[1]
		if err := UpdateTrust(func(s *TrustStore) { s.AddRoot(added) }); err != nil {
			t.Fatal(err)
		}
		for _, trusted := range []string{added, other, filepath.Join(other, "part")} {
			if !IsTrustedRoot(trusted) {
				t.Errorf("%s is not trusted after %s was added", trusted, added)
			}
		}
		if IsTrustedRoot(outside) || IsTrustedRoot(base) {
			t.Errorf("trust in %s covers a folder outside of it", added)
		}
		if err := UpdateTrust(func(s *TrustStore) { s.RemoveRoot(other) }); err != nil {
			t.Fatal(err)
		}
		if IsTrustedRoot(added) || IsTrustedRoot(other) {
			t.Errorf("%s is still trusted after %s was removed", added, other)
		}
	}
}
