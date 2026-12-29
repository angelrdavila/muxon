package verifier

import (
	"strings"
	"testing"
)

// The first problem is often far above the end of the output, whatever tool wrote it.
func TestFailureShowsEarlyProblemsOfAnyTool(t *testing.T) {
	for name, line := range map[string]string{
		"go test":  "--- FAIL: TestSum (0.00s)",
		"pytest":   "FAILED tests/test_sum.py::test_sum - assert 1 == 2",
		"tsc":      "src/page.tsx(41,41): error TS7006: Parameter 't' implicitly has an 'any' type.",
		"jest":     "  ✕ adds numbers (3 ms)",
		"cargo":    "error[E0425]: cannot find value `x` in this scope",
		"javac":    "Sum.java:3: error: ';' expected",
		"rspec":    "  1) Sum adds numbers (FAILED - 1)",
		"dotnet":   "  Failed Sums.Adds [12 ms]",
		"stranger": "thing.zz:4 ParseError near token",
	} {
		t.Run(name, func(t *testing.T) {
			output := line + "\n" + strings.Repeat("ok: a step went well, 0 failed\n", 200)
			excerpt, cut := excerptOutput(output, excerptLines)
			got := FormatVerifyFailure(Result{Command: []string{"check"}, Excerpt: excerpt, Highlights: highlights(cut)})
			if !strings.Contains(got, strings.TrimSpace(line)) {
				t.Errorf("the model is not shown %q", line)
			}
			if strings.Count(got, "0 failed") > excerptLines {
				t.Error("a line about success counts as a failure")
			}
		})
	}
}

func TestShortFailureIsShownOnce(t *testing.T) {
	excerpt, cut := excerptOutput("error: broken\n", excerptLines)
	got := FormatVerifyFailure(Result{Command: []string{"check"}, Excerpt: excerpt, Highlights: highlights(cut)})
	if want := "verify failed: check\noutput:\nerror: broken"; got != want {
		t.Errorf("failure = %q, want %q", got, want)
	}
}

func TestExcerptKeepsWholeLinesAndOneHugeLine(t *testing.T) {
	if got, cut := excerptOutput("a\n"+strings.Repeat("x", excerptBytes-5)+"\nend", excerptLines); !strings.HasSuffix(got, "\nend") || len(cut) != 1 {
		t.Errorf("excerpt of %d bytes, %d lines cut, want one line cut", len(got), len(cut))
	}
	if got, _ := excerptOutput(strings.Repeat("y", 3*excerptBytes), excerptLines); len(got) != excerptBytes {
		t.Errorf("huge line gives %d bytes, want %d", len(got), excerptBytes)
	}
}
