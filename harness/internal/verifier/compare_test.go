package verifier

import (
	"strings"
	"testing"
)

const mochaOutput = `
  issues
    ✔ should be tested with dist (304ms)
    1) should support max content length
    ✔ should respect the timeout (311ms)
  supports http with nodejs
    ✔ should support max body length (128ms)

  99 passing (48s)
  1 failing

  1) supports http with nodejs
       should support max content length:

      Uncaught AssertionError [ERR_ASSERTION]: 'status code 400' == 'maxContentLength exceeded'
      + expected - actual

      at Timeout._onTimeout (file:///testbed/test/unit/adapters/http.js:581:16)
      at listOnTimeout (node:internal/timers:581:17)
`

const goOutput = `--- FAIL: TestParse (0.00s)
    parse_test.go:12: got 1, want 2
FAIL
FAIL	example.com/m/parse	0.004s
ok  	example.com/m/store	0.010s
FAIL
`

const pytestOutput = `tests/test_a.py ..F.                                                     [100%]
=================================== FAILURES ===================================
E       assert 1 == 2
tests/test_a.py:9: AssertionError
=========================== short test summary info ============================
FAILED tests/test_a.py::test_total - assert 1 == 2
========================= 1 failed, 3 passed in 0.03s ==========================
`

const surefireOutput = `[ERROR] Failures:
[ERROR]   TotalTest.adds:14 expected: <2> but was: <1>
[ERROR] Tests run: 12, Failures: 1, Errors: 0, Skipped: 0
[INFO] BUILD FAILURE
`

func TestCompare(t *testing.T) {
	replace := func(s string, pairs ...string) string {
		for i := 0; i < len(pairs); i += 2 {
			if !strings.Contains(s, pairs[i]) {
				t.Fatalf("%q is not in the output", pairs[i])
			}
		}
		return strings.NewReplacer(pairs...).Replace(s)
	}
	tests := []struct {
		name          string
		before, after string
		beforeExit    int
		afterExit     int
		wantSame      bool
		wantNew       string
	}{
		{name: "mocha, other timings", before: mochaOutput, wantSame: true,
			after: replace(mochaOutput, "(304ms)", "(298ms)", " (311ms)", "", "(48s)", "(47s)")},
		{name: "mocha, moved lines and a new passing test", before: mochaOutput, wantSame: true,
			after: replace(mochaOutput, "http.js:581:16", "http.js:593:16", "99 passing", "100 passing", "  supports http with nodejs\n    ✔", "    ✔ should throw an error on abort\n  supports http with nodejs\n    ✔")},
		{name: "mocha, one more failure", before: mochaOutput, wantNew: "2 failing", beforeExit: 1, afterExit: 2,
			after: replace(mochaOutput, "1 failing", "2 failing", "99 passing", "98 passing")},
		{name: "mocha, another test fails with the same message", before: mochaOutput,
			after: replace(mochaOutput, "       should support max content length:", "       should support max body length:")},
		{name: "mocha, tests went missing", before: mochaOutput,
			after: replace(mochaOutput, "99 passing", "40 passing")},
		{name: "go, the same", before: goOutput, wantSame: true,
			after: replace(goOutput, "parse_test.go:12", "parse_test.go:20", "0.004s", "0.113s", "0.010s", "(cached)")},
		{name: "go, another test", before: goOutput, wantNew: "TestStore",
			after: replace(goOutput, "--- FAIL: TestParse", "--- FAIL: TestStore")},
		{name: "go, does not build", before: goOutput, wantNew: "build failed",
			after: "# example.com/m/store\nstore.go:3:1: syntax error\nFAIL\texample.com/m/store [build failed]\n" + goOutput},
		{name: "pytest, a new passing test", before: pytestOutput, wantSame: true,
			after: replace(pytestOutput, "3 passed in 0.03s", "4 passed in 0.10s", "test_a.py:9", "test_a.py:19")},
		{name: "pytest, numbered test", before: pytestOutput, wantNew: "test_total2",
			after: replace(pytestOutput, "::test_total ", "::test_total2 ")},
		{name: "pytest, one old failure fixed", wantSame: true,
			before: replace(pytestOutput, "FAILED tests", "FAILED tests/test_b.py::test_b - KeyError\nFAILED tests", "1 failed, 3 passed", "2 failed, 2 passed"),
			after:  pytestOutput},
		{name: "surefire, the same", before: surefireOutput, wantSame: true,
			after: replace(surefireOutput, "Tests run: 12", "Tests run: 13")},
		{name: "surefire, an error more", before: surefireOutput, wantNew: "Errors: 1",
			after: replace(surefireOutput, "Errors: 0", "Errors: 1")},
		{name: "unlisted tool that says error", wantSame: true,
			before: "checking zorble\nerror: gribble is not wibbled\n2 errors\n", after: "checking zorble\nerror: gribble is not wibbled\n2 errors\n"},
		{name: "unlisted tool, new problem", wantNew: "frob",
			before: "error: gribble is not wibbled\n", after: "error: frob is not wibbled\n"},
		{name: "unlisted tool with words muxon does not know", before: "gribble BROKEN\n", after: "gribble BROKEN\n"},
		{name: "no output", before: "", after: ""},
		{name: "higher exit code", before: goOutput, after: goOutput, beforeExit: 1, afterExit: 137},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.beforeExit == 0 {
				tt.beforeExit, tt.afterExit = 1, 1
			}
			cmd := []string{"check"}
			got := Compare(Result{Command: cmd, ExitCode: tt.beforeExit, output: tt.before}, Result{Command: cmd, ExitCode: tt.afterExit, output: tt.after})
			if got.Same != tt.wantSame {
				t.Errorf("Compare().Same = %v, want %v; new: %q", got.Same, tt.wantSame, got.New)
			}
			if added := strings.Join(got.New, "\n"); tt.wantNew != "" && !strings.Contains(added, tt.wantNew) {
				t.Errorf("Compare().New = %q, want a line with %q", added, tt.wantNew)
			}
		})
	}
}

func TestCompareNeedsTwoFailedRunsOfOneCommand(t *testing.T) {
	failed := Result{Command: []string{"check"}, ExitCode: 1, output: goOutput}
	for name, before := range map[string]Result{
		"passed before":   {Command: failed.Command, Passed: true, output: "ok"},
		"timed out":       {Command: failed.Command, ExitCode: -1, TimedOut: true, output: goOutput},
		"another command": {Command: []string{"other"}, ExitCode: 1, output: goOutput},
		"no earlier run":  {},
	} {
		if Compare(before, failed).Same {
			t.Errorf("%s: Compare().Same = true, want false", name)
		}
	}
	if !Compare(failed, failed).Same {
		t.Error("the same run twice: Compare().Same = false, want true")
	}
}
