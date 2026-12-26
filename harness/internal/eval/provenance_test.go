package eval

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/director"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
)

func TestTaskContentHashChangesWithTask(t *testing.T) {
	first := Task{ID: "t", Prompt: "fix"}
	second := Task{ID: "t", Prompt: "fix differently"}
	if TaskContentHash(first) == "" {
		t.Fatal("task hash is empty")
	}
	if TaskContentHash(first) == TaskContentHash(second) {
		t.Fatal("changed task content produced the same hash")
	}
}

func TestGraderContentHashChangesWithCheckFiles(t *testing.T) {
	base := t.TempDir()
	check := filepath.Join(base, "checks", "hidden")
	if err := os.MkdirAll(check, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(check, "hidden_test.go"), []byte("package sum\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := Task{ID: "t", Prompt: "fix", Check: Check{Cmd: []string{"go", "test", "."}, Files: "checks/hidden"}}
	first := GraderContentHash(task, base)
	if err := os.WriteFile(filepath.Join(check, "hidden_test.go"), []byte("package sum\n// changed\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	second := GraderContentHash(task, base)
	if first == "" || first == second {
		t.Fatalf("grader hash did not change: %q then %q", first, second)
	}
}

func TestMatrixContentHashChangesWithFeatures(t *testing.T) {
	first := MatrixContentHash([]ModelSpec{{ModelID: "m", Features: map[string]bool{"loop_detection": true}}})
	second := MatrixContentHash([]ModelSpec{{ModelID: "m", Features: map[string]bool{"loop_detection": false}}})
	if first == "" || first == second {
		t.Fatalf("matrix hash did not change: %q then %q", first, second)
	}
}

func TestRunTrialRetainsEvidence(t *testing.T) {
	base := t.TempDir()
	checkDir := filepath.Join(base, "checks", "hidden")
	if err := os.MkdirAll(checkDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(checkDir, "hidden_test.go"), []byte("package sum\n\nimport \"testing\"\n\nfunc TestHidden(t *testing.T) {\n\tif Sum(2, 3) != 5 {\n\t\tt.Fatal(Sum(2, 3))\n\t}\n}\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	task := Task{
		ID: "fix-test-001", Prompt: "fix the failing test", Fixture: "go-failing-test",
		Check: Check{Cmd: []string{"go", "test", "."}, Files: "checks/hidden"},
	}
	artifactDir := filepath.Join(base, "artifacts", "cell")
	res, err := RunTrial(context.Background(), task, TrialOptions{
		Provider:    scripted.New(director.M0ScriptedResponses()),
		Trusted:     true,
		TaskDir:     base,
		Trial:       1,
		Timeout:     time.Minute,
		ArtifactDir: artifactDir,
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"trace.jsonl", "original.patch", "candidate.patch", "grader.log", "cell.json"} {
		path := filepath.Join(artifactDir, name)
		if _, err := os.Stat(path); err != nil {
			t.Errorf("missing artifact %s: %v", name, err)
		}
	}
	if state := ValidateArtifacts([]ResultRow{res.Row}); len(state) != 0 {
		t.Fatalf("complete trial reported artifact gaps: %+v", state)
	}
}

func TestValidateArtifactsReportsGaps(t *testing.T) {
	dir := t.TempDir()
	states := ValidateArtifacts([]ResultRow{{CellID: "c1", ArtifactDir: dir}})
	if len(states) != 1 {
		t.Fatalf("states = %+v, want one gap", states)
	}
	if !strings.Contains(strings.Join(states[0].Missing, ","), "trace.jsonl") {
		t.Fatalf("missing = %v, want trace.jsonl", states[0].Missing)
	}
}

func TestValidateArtifactsSkipsLegacyRows(t *testing.T) {
	if states := ValidateArtifacts([]ResultRow{{CellID: "legacy"}}); len(states) != 0 {
		t.Fatalf("legacy rows must not require artifacts: %+v", states)
	}
}
