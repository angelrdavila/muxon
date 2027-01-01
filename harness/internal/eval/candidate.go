package eval

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

// errProtectedChange means that the model changed a test or a test config, which
// is a failed trial.
var errProtectedChange = errors.New("protected candidate change")

type candidateWorkspace struct {
	baseDir       string
	originalDir   string
	gradeDir      string
	originalPatch string
	patch         string
}

func prepareCandidateWorkspace(work string) (*candidateWorkspace, error) {
	root, err := os.MkdirTemp("", "muxon-eval-candidate-")
	if err != nil {
		return nil, err
	}
	c := &candidateWorkspace{
		baseDir:     filepath.Join(root, "base"),
		originalDir: filepath.Join(root, "original"),
		gradeDir:    filepath.Join(root, "candidate"),
	}
	if err := c.populate(work); err != nil {
		c.Close()
		return nil, err
	}
	return c, nil
}

func (c *candidateWorkspace) populate(work string) error {
	for _, dir := range []string{c.baseDir, c.originalDir, c.gradeDir} {
		if err := os.MkdirAll(dir, 0o755); err != nil { //nolint:gosec // G301: the non-root grading container must read the mounted candidate
			return err
		}
	}
	if _, err := copyTree(work, c.baseDir); err != nil {
		return fmt.Errorf("snapshot pristine fixture: %w", err)
	}
	for _, dir := range []string{c.originalDir, c.gradeDir} {
		if _, err := copyTree(c.baseDir, dir); err != nil {
			return err
		}
		if err := initEvalGit(dir); err != nil {
			return err
		}
	}
	return nil
}

func (c *candidateWorkspace) Close() {
	_ = os.RemoveAll(filepath.Dir(c.baseDir))
}

func (c *candidateWorkspace) Build(work string) error {
	baseFiles, err := hashEvalFiles(c.baseDir, nil)
	if err != nil {
		return err
	}
	workFiles, err := hashEvalFiles(work, baseFiles)
	if err != nil {
		return err
	}
	if err := c.syncFiles(baseFiles, workFiles, work, c.originalDir, true); err != nil {
		return err
	}
	if err := c.syncFiles(baseFiles, workFiles, work, c.gradeDir, false); err != nil {
		return err
	}
	c.originalPatch, err = evalGitDiff(c.originalDir)
	if err != nil {
		return err
	}
	c.patch, err = evalGitDiff(c.gradeDir)
	return err
}

type evalFile struct {
	sum  [32]byte
	mode os.FileMode
}

// hashEvalFiles hashes the files under root. With base, the files of the pristine
// fixture, it skips build output that the fixture does not have.
func hashEvalFiles(root string, base map[string]evalFile) (map[string]evalFile, error) {
	files := map[string]evalFile{}
	err := filepath.Walk(root, func(path string, info os.FileInfo, walkErr error) error {
		if walkErr != nil {
			return walkErr
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if rel == "." {
			return nil
		}
		if info.IsDir() {
			if skipEvalDir(rel, info.Name()) || base != nil && security.IsBulkDir(info.Name()) && !hasFileUnder(base, rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() {
			return fmt.Errorf("unsupported candidate file %s", rel)
		}
		data, err := os.ReadFile(path) //nolint:gosec // G304: path comes from walking an evaluator-owned workspace
		if err != nil {
			return err
		}
		files[rel] = evalFile{sum: sha256.Sum256(data), mode: info.Mode()}
		return nil
	})
	return files, err
}

func skipEvalDir(rel, base string) bool {
	if base == ".git" || base == ".muxon" {
		return true
	}
	switch base {
	case "node_modules", ".venv", "__pycache__", ".pytest_cache":
		return true
	}
	return false
}

func hasFileUnder(files map[string]evalFile, dir string) bool {
	for name := range files {
		if strings.HasPrefix(name, dir+"/") {
			return true
		}
	}
	return false
}

func (c *candidateWorkspace) syncFiles(base, work map[string]evalFile, workRoot, dst string, includeTests bool) error {
	if err := syncBaseFiles(base, work, workRoot, dst); err != nil {
		return err
	}
	return syncNewFiles(base, work, workRoot, dst, includeTests)
}

func syncBaseFiles(base, work map[string]evalFile, workRoot, dst string) error {
	for rel, before := range base {
		after, ok := work[rel]
		if ok && after.sum == before.sum {
			continue
		}
		if verifier.ProtectedTestPath(rel) || protectedEvalConfig(rel) {
			return fmt.Errorf("%w %s", errProtectedChange, rel)
		}
		if !ok {
			if err := os.Remove(filepath.Join(dst, filepath.FromSlash(rel))); err != nil && !os.IsNotExist(err) {
				return err
			}
			continue
		}
		if err := syncEvalFile(workRoot, dst, rel, after.mode); err != nil {
			return err
		}
	}
	return nil
}

func syncNewFiles(base, work map[string]evalFile, workRoot, dst string, includeTests bool) error {
	for rel, after := range work {
		if _, ok := base[rel]; ok {
			continue
		}
		if verifier.ProtectedTestPath(rel) {
			if !includeTests {
				continue
			}
		} else if protectedEvalConfig(rel) {
			return fmt.Errorf("%w %s", errProtectedChange, rel)
		} else if !allowedEvalArtifact(rel) {
			continue
		}
		if err := syncEvalFile(workRoot, dst, rel, after.mode); err != nil {
			return err
		}
	}
	return nil
}

func syncEvalFile(workRoot, dst, rel string, mode os.FileMode) error {
	name := filepath.FromSlash(rel)
	return copyEvalFile(filepath.Join(workRoot, name), filepath.Join(dst, name), mode)
}

func protectedEvalConfig(rel string) bool {
	rel = filepath.ToSlash(rel)
	base := filepath.Base(rel)
	if strings.HasPrefix(rel, ".github/") || strings.HasPrefix(rel, ".muxon/") || strings.HasPrefix(rel, ".git/") {
		return true
	}
	switch base {
	case "muxon.toml", "pytest.ini", "tox.ini", "conftest.py", "jest.config.js", "vitest.config.js":
		return true
	}
	return strings.HasPrefix(rel, "tests/") || strings.HasPrefix(rel, "test/") || strings.HasPrefix(rel, "spec/")
}

func allowedEvalArtifact(rel string) bool {
	base := filepath.Base(rel)
	if strings.HasSuffix(base, ".log") || strings.HasSuffix(base, ".tmp") || strings.HasSuffix(base, ".out") || strings.HasSuffix(base, ".exe") {
		return false
	}
	return true
}

func copyEvalFile(src, dst string, mode os.FileMode) error {
	in, err := os.Open(src) //nolint:gosec // G304: src comes from walking the candidate workspace
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	if err := os.MkdirAll(filepath.Dir(dst), 0o755); err != nil { //nolint:gosec // G301: the non-root grading container must read the mounted candidate
		return err
	}
	out, err := os.OpenFile(dst, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode.Perm()) //nolint:gosec // G304: dst stays inside the evaluator workspace
	if err != nil {
		return err
	}
	_, copyErr := io.Copy(out, in)
	closeErr := out.Close()
	if copyErr != nil {
		return copyErr
	}
	return closeErr
}

func initEvalGit(dir string) error {
	commands := [][]string{
		{"init"}, {"config", "user.email", "eval@muxon.local"}, {"config", "user.name", "muxon eval"},
		{"add", "-A"}, {"commit", "-m", "baseline", "--allow-empty"},
	}
	for _, argv := range commands {
		cmd := exec.Command("git", append([]string{"-C", dir}, argv...)...) //nolint:gosec // G204: fixed git arguments on an evaluator directory
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("initialize evaluator baseline: %w: %s", err, output)
		}
	}
	return nil
}

func evalGitDiff(dir string) (string, error) {
	add := exec.Command("git", "-C", dir, "add", "-A") //nolint:gosec // G204: fixed git arguments on an evaluator directory
	if output, err := add.CombinedOutput(); err != nil {
		return "", fmt.Errorf("stage evaluator candidate: %w: %s", err, output)
	}
	diff := exec.Command("git", "-C", dir, "diff", "--cached", "--binary", "HEAD") //nolint:gosec // G204: fixed git arguments on an evaluator directory
	output, err := diff.Output()
	if err != nil {
		return "", fmt.Errorf("diff evaluator candidate: %w", err)
	}
	return string(bytes.TrimSpace(output)), nil
}

func writeEvalArtifact(dir, name, body string) error {
	if dir == "" || body == "" {
		return nil
	}
	return writeEvalArtifactAlways(dir, name, body)
}

func writeEvalArtifactAlways(dir, name, body string) error {
	if dir == "" {
		return nil
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), []byte(body+"\n"), 0o600)
}

func copyEvalArtifact(dir, name, src string) error {
	if dir == "" || src == "" {
		return nil
	}
	data, err := os.ReadFile(src) //nolint:gosec // G304: src is the trace the harness just wrote
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	return os.WriteFile(filepath.Join(dir, name), data, 0o600) //nolint:gosec // G703: name is a fixed artifact name
}

func evalArtifactName(cellID string) string {
	sum := sha256.Sum256([]byte(cellID))
	return hex.EncodeToString(sum[:8])
}
