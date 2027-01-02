package security

import (
	"os"
	"path/filepath"
	"testing"
)

func TestTrustHoldsForEveryPathToAFolder(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv("MUXON_TRUST", "")
	base := t.TempDir()
	folder, link := filepath.Join(base, "zorp"), filepath.Join(base, "link")
	for _, dir := range []string{filepath.Join(folder, "inside"), filepath.Join(base, "zorp-2")} {
		if err := os.MkdirAll(dir, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(folder, link); err != nil {
		t.Skip("this system makes no links:", err)
	}
	for _, trusted := range []string{folder, link} {
		if err := UpdateTrust(func(s *TrustStore) { *s = TrustStore{}; s.AddRoot(trusted) }); err != nil {
			t.Fatal(err)
		}
		for path, want := range map[string]bool{
			folder: true, link: true, filepath.Join(folder, "inside"): true, filepath.Join(link, "inside"): true,
			base: false, filepath.Join(base, "zorp-2"): false, filepath.Join(base, "gone"): false,
		} {
			if got := IsTrustedRoot(path); got != want {
				t.Errorf("with trust in %s: IsTrustedRoot(%s) = %t, want %t", trusted, path, got, want)
			}
		}
		for _, other := range []string{folder, link} {
			s := TrustStore{Roots: []string{trusted}}
			if s.RemoveRoot(other); len(s.Roots) != 0 {
				t.Errorf("RemoveRoot(%s) left %q", other, s.Roots)
			}
		}
	}
}
