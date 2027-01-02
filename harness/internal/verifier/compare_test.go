package verifier

import (
	"os"
	"path/filepath"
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

func TestCompareIgnoresValuesThatChangeOnEveryRun(t *testing.T) {
	temp := func(parts ...string) string {
		return filepath.Join(append([]string{os.TempDir()}, parts...)...)
	}
	escaped := func(path string) string { return strings.ReplaceAll(path, `\`, `\\`) }
	const failed = "--- FAIL: TestZorp (0.10s)\n"
	tests := []struct {
		name          string
		before, after string
		wantSame      bool
	}{
		{"random temp folder", "can't remove " + temp("TestWatch1846511241", "002") + ": in use", "can't remove " + temp("TestWatch699188662", "002") + ": in use", true},
		{"temp folder without digits", "open " + temp("tmpabqzxw", "a.txt") + ": denied", "open " + temp("tmpkfjwpe", "a.txt") + ": denied", true},
		{"numbered temp folders", "open " + temp("zorble-of-me", "zorble-12", "a.txt"), "open " + temp("zorble-of-me", "zorble-13", "a.txt"), true},
		{"escaped temp path", `no "` + escaped(temp("run-12", "x", "none")) + `" here`, `no "` + escaped(temp("run-13", "x", "none")) + `" here`, true},
		{"another file in a temp folder", "open " + temp("tmpabqzxw", "a.txt"), "open " + temp("tmpkfjwpe", "b.txt"), false},
		{"id with a time", "session=20261230T190402Z-4b640f broke", "session=20261230T190855Z-523994 broke", true},
		{"log line with a goroutine", `2026/12/30 13:04:03 ERROR it ended stack="goroutine 3255 [running]"`, `2026/12/30 14:18:56 ERROR it ended stack="goroutine 3289 [running]"`, true},
		{"time with a zone", "2026-12-30T13:04:03.120+01:00 ERROR zorp", "2026-12-31T09:14:53.007+01:00 ERROR zorp", true},
		{"another message at another time", "2026/12/30 13:04:03 ERROR zorp", "2026/12/30 13:08:55 ERROR frob", false},
		{"uuid", "job 1b4e28ba-2fa1-11d2-883f-0016d3cca427 lost", "job 6fa459ea-ee8a-3ca4-894e-db77e160355e lost", true},
		{"hash", "wrong commit 3e0eff6", "wrong commit 4ba3935a", true},
		{"random word", "GET /FDO3RXB3YMXUQPFGESZKLEGAKT/page.js", "GET /QMCJU53U65UAU2QZVQ3EZXMC4S/page.js", true},
		{"port and process", "127.0.0.1:55889 refused, pid=4120", "127.0.0.1:64707 refused, pid=18844", true},

		{"short number", "got 1, want 2", "got 3, want 2", false},
		{"numbered test", "FAIL TestUtf8ToUtf16", "FAIL TestUtf8ToUtf32", false},
		{"test named after an issue", "FAIL TestIssue12345", "FAIL TestIssue12399", false},
		{"test with a large parameter", "FAILED test_port[8080]", "FAILED test_port[9090]", false},
		{"long names", "FAIL TestParsesTheUtf8Header", "FAIL TestParsesTheUtf8Footer", false},
		{"more errors than before", "found 1200 errors", "found 1201 errors", false},
		{"one more failure of the same form", "error: lost 7f3a9c21", "error: lost 88b1d0ce\nerror: lost 19ac44e7", false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cmd := []string{"check"}
			got := Compare(Result{Command: cmd, ExitCode: 1, output: failed + tt.before}, Result{Command: cmd, ExitCode: 1, output: failed + tt.after})
			if got.Same != tt.wantSame {
				t.Errorf("Compare(%q, %q).Same = %v, want %v; new: %q", tt.before, tt.after, got.Same, tt.wantSame, got.New)
			}
		})
	}
}

func TestTempPathsOfAFolderThatEndsInASeparator(t *testing.T) {
	dir := t.TempDir()
	temp := tempPaths(dir + string(filepath.Separator))
	if temp == nil {
		t.Fatal("tempPaths() = nil")
	}
	masked := func(run string) string {
		return temp.ReplaceAllString(filepath.Join(dir, run, "a.txt"), "#/$1")
	}
	if first, second := masked("run-12"), masked("run-13"); first != second || !strings.HasSuffix(first, "#/a.txt") {
		t.Errorf("the paths became %q and %q, want the same one that ends in #/a.txt", first, second)
	}
}

func TestTempPathsNeedsAFolder(t *testing.T) {
	for _, dir := range []string{"", ".", "tmp", filepath.VolumeName(os.TempDir()) + string(filepath.Separator)} {
		if got := tempPaths(dir); got != nil {
			t.Errorf("tempPaths(%q) = %v, want nil", dir, got)
		}
	}
}
