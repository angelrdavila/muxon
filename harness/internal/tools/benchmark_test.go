package tools

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

func newBenchmarkEnv(t *testing.T, policy *BenchmarkPolicy, session *SessionState) *Env {
	t.Helper()
	ws, err := workspace.Open(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return &Env{Workspace: ws, Trusted: true, Session: session, BenchmarkPolicy: policy}
}

func TestApproveMutationRejectsBenchmarkProtectedPath(t *testing.T) {
	env := newBenchmarkEnv(t, &BenchmarkPolicy{ProtectedPaths: []string{"grader"}}, &SessionState{})
	approval, err := env.ApproveMutation("grader/check_test.go")
	if err == nil || !strings.Contains(err.Error(), "protected") {
		t.Fatalf("ApproveMutation(grader/check_test.go) error = %v, want protected rejection", err)
	}
	if approval.Path != "" {
		t.Fatalf("rejected approval = %+v, want zero value", approval)
	}
}

func TestApproveMutationProtectsMetadataPaths(t *testing.T) {
	env := newBenchmarkEnv(t, &BenchmarkPolicy{}, &SessionState{})
	for _, name := range []string{".git/config", ".muxon/sessions/s1/trace.jsonl"} {
		if _, err := env.ApproveMutation(name); err == nil {
			t.Errorf("ApproveMutation(%q) allowed a metadata path", name)
		}
	}
}

func TestApproveMutationRejectsExistingTestEditInBenchmark(t *testing.T) {
	env := newBenchmarkEnv(t, &BenchmarkPolicy{}, &SessionState{})
	path := filepath.Join(env.Workspace.Root(), "sum_test.go")
	if err := os.WriteFile(path, []byte("package sum\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := env.ApproveMutation("sum_test.go"); err == nil || !strings.Contains(err.Error(), "protected") {
		t.Fatalf("ApproveMutation(existing test) error = %v, want protected rejection", err)
	}
}

func TestApproveMutationAllowsCandidateTestInBenchmark(t *testing.T) {
	session := &SessionState{}
	env := newBenchmarkEnv(t, &BenchmarkPolicy{}, session)
	approval, err := env.ApproveMutation("sum_test.go")
	if err != nil {
		t.Fatalf("ApproveMutation(new test) error = %v, want allowed", err)
	}
	approval.Record(session)
	if len(session.ProtectedFilesChanged) != 0 {
		t.Fatalf("candidate test marked protected: %v", session.ProtectedFilesChanged)
	}
	if len(session.CandidateTestFiles) != 1 || session.CandidateTestFiles[0] != "sum_test.go" {
		t.Fatalf("candidate test files = %v", session.CandidateTestFiles)
	}
}

func TestApproveMutationJournalsProtectedEditOutsideBenchmark(t *testing.T) {
	session := &SessionState{}
	env := newBenchmarkEnv(t, nil, session)
	path := filepath.Join(env.Workspace.Root(), ".github", "workflows", "ci.yml")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("on: push\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	approval, err := env.ApproveMutation(".github/workflows/ci.yml")
	if err != nil {
		t.Fatalf("non-benchmark protected edit must be allowed: %v", err)
	}
	approval.Record(session)
	if len(session.ProtectedFilesChanged) != 1 || session.ProtectedFilesChanged[0] != ".github/workflows/ci.yml" {
		t.Fatalf("protected files = %v", session.ProtectedFilesChanged)
	}
}

func TestBenchmarkPolicyValidateRejectsEscapes(t *testing.T) {
	for _, name := range []string{"../outside", "/absolute", "a/../../b", "."} {
		policy := &BenchmarkPolicy{ProtectedPaths: []string{name}}
		if err := policy.Validate(); err == nil {
			t.Errorf("Validate() accepted %q", name)
		}
	}
}
