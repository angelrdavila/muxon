package eval

import (
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
)

func copyTree(src, dst string) ([]string, error) {
	var written []string
	err := filepath.Walk(src, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		if rel == "." {
			return os.MkdirAll(dst, 0o755)
		}
		if info.IsDir() && (info.Name() == ".git" || info.Name() == ".muxon") {
			return filepath.SkipDir
		}
		target := filepath.Join(dst, rel)
		if info.IsDir() {
			return os.MkdirAll(target, 0o755)
		}
		if _, err := os.Stat(target); err == nil {
			return fmt.Errorf("check file %s already exists in the workspace", rel)
		}
		if err := copyFile(path, target, info.Mode()); err != nil {
			return err
		}
		written = append(written, target)
		return nil
	})
	return written, err
}

func copyFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil {
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_EXCL|os.O_WRONLY, mode.Perm())
	if err != nil {
		return err
	}
	defer out.Close()
	_, err = io.Copy(out, in)
	return err
}

func removePaths(paths []string) {
	for i := len(paths) - 1; i >= 0; i-- {
		_ = os.Remove(paths[i])
	}
}

// gitBaseline makes dir a git repository with its files in one commit. The repository has
// an author, because what runs in dir may commit too.
func gitBaseline(dir string) error {
	if err := evalGit(dir, "init", "-q", "--template="); err != nil {
		return err
	}
	config, err := os.OpenFile(filepath.Join(dir, ".git", "config"), os.O_APPEND|os.O_WRONLY, 0) //nolint:gosec // G304: the repository that git just made in an evaluator directory
	if err != nil {
		return err
	}
	_, err = config.WriteString("[user]\n\temail = eval@muxon.local\n\tname = muxon eval\n")
	if err := errors.Join(err, config.Close()); err != nil {
		return err
	}
	if err := evalGit(dir, "add", "-A"); err != nil {
		return err
	}
	// A new repository needs no maintenance, which commit would start as another program.
	return evalGit(dir, "-c", "maintenance.auto=false", "-c", "gc.auto=0", "commit", "-q", "-m", "baseline", "--allow-empty")
}

func evalGit(dir string, args ...string) error {
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) //nolint:gosec // G204: fixed git arguments on an evaluator directory
	if output, err := cmd.CombinedOutput(); err != nil {
		return fmt.Errorf("make the git baseline: %w: %s", err, output)
	}
	return nil
}

func findDir(name string, bases []string) (string, error) {
	if name == "" {
		return "", fmt.Errorf("empty path")
	}
	if filepath.IsAbs(name) {
		st, err := os.Stat(name)
		if err != nil {
			return "", err
		}
		if !st.IsDir() {
			return "", fmt.Errorf("%s is not a directory", name)
		}
		return name, nil
	}
	for _, base := range bases {
		if base == "" {
			continue
		}
		cand := filepath.Join(base, name)
		if st, err := os.Stat(cand); err == nil && st.IsDir() {
			return cand, nil
		}
	}
	return "", fmt.Errorf("directory %q not found", name)
}

func fixtureCandidates(name string, extra []string) []string {
	var bases []string
	bases = append(bases, extra...)
	wd, _ := os.Getwd()
	bases = append(bases,
		wd,
		filepath.Join(wd, "evals", "fixtures"),
		filepath.Join(wd, "..", "evals", "fixtures"),
		filepath.Join(wd, "testdata", "fixtures"),
		filepath.Join(wd, "harness", "testdata", "fixtures"),
		filepath.Join(wd, "..", "testdata", "fixtures"),
		filepath.Join(wd, "..", "..", "testdata", "fixtures"),
	)
	return bases
}

func overrideKey(ov map[string]string) string {
	if len(ov) == 0 {
		return ""
	}
	keys := make([]string, 0, len(ov))
	for k := range ov {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+ov[k])
	}
	return strings.Join(parts, ",")
}
