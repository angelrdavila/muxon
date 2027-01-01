package testutil

import (
	"io"
	"os"
	"path/filepath"
	"testing"
)

// startFolder is the folder of the tested package, where go test starts a test. A test may
// leave it later.
var startFolder, startErr = os.Getwd()

// CopyFixture copies testdata/fixtures/<name> of this module, or of one around it, into a
// temp directory. It does not ask the test binary for the path of its source, which
// -trimpath removes.
func CopyFixture(t *testing.T, name string) string {
	t.Helper()
	if startErr != nil {
		t.Fatal(startErr)
	}
	for dir := startFolder; ; dir = filepath.Dir(dir) {
		src := filepath.Join(dir, "testdata", "fixtures", name)
		if _, err := os.Stat(src); err == nil {
			dst := t.TempDir()
			if err := copyDir(src, dst); err != nil {
				t.Fatal(err)
			}
			return dst
		}
		if dir == filepath.Dir(dir) {
			t.Fatalf("no fixture %q in %s or above it", name, startFolder)
		}
	}
}

func copyDir(src, dst string) error {
	return filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		return copyFile(path, target)
	})
}

func copyFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

// ReadFile reads an absolute path.
func ReadFile(path string) ([]byte, error) {
	return os.ReadFile(path)
}
