package verifier

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/PLACEHOLDER/muxon/harness/internal/testutil"
)

func TestRunRejectsStartFailure(t *testing.T) {
	res, err := Run(context.Background(), t.TempDir(), []string{"muxon-command-that-does-not-exist"})
	if err == nil {
		t.Fatalf("Run(missing command) = %+v, nil error; want start failure", res)
	}
	if res.Passed {
		t.Fatalf("Run(missing command) = %+v, want passed=false", res)
	}
}

func TestVerifierOnFixture(t *testing.T) {
	dir := testutil.CopyFixture(t, "go-failing-test")
	ctx := context.Background()
	cmd, ok := ResolveCommand(dir)
	if !ok {
		t.Fatal("expected go test command")
	}
	res, err := Run(ctx, dir, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if res.Passed {
		t.Fatal("expected failing tests before fix")
	}
	// apply fix
	bug := filepath.Join(dir, "sum.go")
	fixed := []byte(`package sum

func Sum(a, b int) int {
	return a + b
}
`)
	if err := os.WriteFile(bug, fixed, 0o644); err != nil {
		t.Fatal(err)
	}
	res, err = Run(ctx, dir, cmd)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Passed {
		t.Fatalf("expected pass after fix: %s", res.Excerpt)
	}
}

func TestVerifyFailureShowsTheOutput(t *testing.T) {
	const output = "./sum.go:4:9: undefined: x"
	for _, bundle := range []GoBundle{{}, {Failures: []Failure{{Test: "TestSum"}}}} {
		if got := FormatVerifyFailure(Result{Excerpt: output}, bundle); !strings.Contains(got, output) {
			t.Errorf("the model is not told why verify failed: %q", got)
		}
	}
}
