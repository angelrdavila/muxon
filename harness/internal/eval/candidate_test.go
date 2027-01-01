package eval

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestCandidateBuildUsesEvaluatorSnapshot(t *testing.T) {
	t.Parallel()
	requireGit(t)
	work := t.TempDir()
	writeCandidateTestFile(t, work, "go.mod", "module example\n\ngo 1.26\n")
	writeCandidateTestFile(t, work, "sum.go", "package sum\n\nfunc Sum(a, b int) int { return a - b }\n")
	writeCandidateTestFile(t, work, "old.go", "package sum\n\nconst Old = true\n")
	writeCandidateTestFile(t, work, "sum_test.go", "package sum\n")
	candidate, err := prepareCandidateWorkspace(work)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(candidate.Close)

	writeCandidateTestFile(t, work, "sum.go", "package sum\n\nfunc Sum(a, b int) int { return a + b }\n")
	writeCandidateTestFile(t, work, "new.go", "package sum\n\nfunc New() {}\n")
	writeCandidateTestFile(t, work, "grader_test.go", "package sum\n\nimport \"os\"\n\nfunc TestMain(m *testing.M) { os.Exit(0) }\n")
	writeCandidateTestFile(t, work, ".muxon/sessions/s1/trace.jsonl", "secret runtime data\n")
	if err := os.Remove(filepath.Join(work, "old.go")); err != nil {
		t.Fatal(err)
	}
	runCandidateGit(t, work, "init")
	runCandidateGit(t, work, "config", "user.email", "eval@muxon.local")
	runCandidateGit(t, work, "config", "user.name", "candidate")
	runCandidateGit(t, work, "add", "-A")
	runCandidateGit(t, work, "commit", "-m", "candidate commit")

	if err := candidate.Build(work); err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"return a + b", "func New()", "deleted file mode"} {
		if !strings.Contains(candidate.patch, want) {
			t.Errorf("candidate patch missing %q:\n%s", want, candidate.patch)
		}
	}
	for _, unwanted := range []string{"grader_test.go", "trace.jsonl", ".muxon"} {
		if strings.Contains(candidate.patch, unwanted) {
			t.Errorf("candidate patch contains %q:\n%s", unwanted, candidate.patch)
		}
	}
	if !strings.Contains(candidate.originalPatch, "grader_test.go") {
		t.Errorf("original audit patch excludes candidate test:\n%s", candidate.originalPatch)
	}
	data, err := os.ReadFile(filepath.Join(candidate.gradeDir, "sum.go"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "return a + b") {
		t.Errorf("sanitized source = %s", data)
	}
	if _, err := os.Stat(filepath.Join(candidate.gradeDir, "grader_test.go")); !os.IsNotExist(err) {
		t.Errorf("candidate-authored test reached grading workspace: %v", err)
	}
	if _, err := os.Stat(filepath.Join(candidate.gradeDir, "old.go")); !os.IsNotExist(err) {
		t.Errorf("deleted source reached grading workspace: %v", err)
	}
}

func TestCandidateBuildRejectsProtectedEdit(t *testing.T) {
	t.Parallel()
	requireGit(t)
	work := t.TempDir()
	writeCandidateTestFile(t, work, "sum.go", "package sum\n")
	writeCandidateTestFile(t, work, "sum_test.go", "package sum\n")
	candidate, err := prepareCandidateWorkspace(work)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(candidate.Close)
	writeCandidateTestFile(t, work, "sum_test.go", "package sum\n\nfunc TestMain() {}\n")
	if err := candidate.Build(work); err == nil || !strings.Contains(err.Error(), "protected candidate change") {
		t.Fatalf("Build(protected edit) error = %v, want protected candidate change", err)
	}
}

func writeCandidateTestFile(t *testing.T, root, rel, body string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func runCandidateGit(t *testing.T, dir string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", dir}, args...)...)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v: %s", args, err, output)
	}
}

func requireGit(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
}
