package eval

import (
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/toolcall"
)

// Cause groups failed trials by what has to be fixed.
type Cause string

// Causes a failed trial can have.
const (
	CauseEditTool     Cause = "edit tool broke"
	CauseLoop         Cause = "model went in circles"
	CauseGaveUp       Cause = "model gave up"
	CauseRounds       Cause = "ran out of tool rounds"
	CauseVisibleTests Cause = "never passed the visible tests"
	CauseUntested     Cause = "finished without a passing test run"
	CauseTestEdit     Cause = "changed a test it must not change"
	CauseBadCall      Cause = "wrote tool calls muxon can't read"
	CauseCheck        Cause = "failed the check"
	CauseHiddenCheck  Cause = "missed a hidden requirement"
	CauseToolCrash    Cause = "tool crashed"
	CauseTimeout      Cause = "ran out of time"
	CauseBudget       Cause = "ran out of session budget"
	CauseProvider     Cause = "model provider failed"
	CauseGrader       Cause = "hidden check did not run"
	CauseHarness      Cause = "muxon error"
)

var causeHints = map[Cause]string{
	CauseEditTool:     "Patches kept being rejected. Look at the patch tool and its error messages.",
	CauseLoop:         "The same call was repeated after a warning. Look at what that call returned.",
	CauseGaveUp:       "The model stopped calling tools, or finished without changing a file.",
	CauseRounds:       "Still working at the limit. Look for wasted rounds, or raise the limit.",
	CauseVisibleTests: "The model saw the test failures and could not fix them.",
	CauseUntested:     "Files changed, but no test run passed before the end.",
	CauseTestEdit:     "The model edited the visible tests instead of only the code.",
	CauseBadCall:      "The model tried to call a tool, twice, in a form muxon can't parse. Look at its reply.",
	CauseCheck:        "The model's turns ended without the result the check asks for.",
	CauseHiddenCheck:  "The visible tests passed. The work missed something the task's doc asks for.",
	CauseToolCrash:    "A tool returned an internal error, which ends the run.",
	CauseTimeout:      "The task's time limit ended the run.",
	CauseBudget:       "The token or cost limit ended the run.",
	CauseProvider:     "Not muxon or the model. Rerun these.",
	CauseGrader:       "The result is unknown. Check the grader before trusting this task.",
	CauseHarness:      "muxon ended the run itself. Fix these first.",
}

// Diagnosis says why one trial failed and where it stopped.
type Diagnosis struct {
	Cause Cause
	Where string
}

// unfinished reports whether a trial ended for a reason outside the trial, so
// that it is neither a pass nor a failure.
func unfinished(row ResultRow) bool {
	switch row.Outcome {
	case OutcomeCancelled, OutcomeNotRun:
		return true
	case OutcomeBudgetStopped:
		return !row.Attempted || row.Reason == reasonRunBudget
	}
	return false
}

func diagnose(row ResultRow, trace traceSummary, graderLog string) Diagnosis {
	progress := describeProgress(trace)
	switch row.Outcome {
	case OutcomeTimeout:
		return Diagnosis{CauseTimeout, progress}
	case OutcomeProviderError:
		return Diagnosis{CauseProvider, clipReason(row.Reason)}
	case OutcomeGraderInvalid:
		return Diagnosis{CauseGrader, clipReason(firstNonEmpty(row.GraderError, row.Reason))}
	case OutcomeBudgetStopped:
		return Diagnosis{CauseBudget, clipReason(firstNonEmpty(trace.endDetail, progress))}
	case OutcomeUnsolved:
		return diagnoseUnsolved(row, trace, graderLog)
	}
	return diagnoseStopped(row, trace, progress)
}

func diagnoseUnsolved(row ResultRow, trace traceSummary, graderLog string) Diagnosis {
	where := graderFailures(graderLog)
	switch {
	case isCheck(row):
		if where == "see grader.log" && graderLog != "" {
			where = clipReason(graderLog)
		}
		return Diagnosis{CauseCheck, where}
	case trace.endReason != "no_changes":
		return Diagnosis{CauseHiddenCheck, where}
	case trace.edits() > 0:
		return Diagnosis{CauseUntested, where}
	default:
		return Diagnosis{CauseGaveUp, "finished without changing a file"}
	}
}

// isCheck reports whether the row is from a small check, whose ids start with
// their section.
func isCheck(row ResultRow) bool {
	section, _, found := strings.Cut(row.TaskID, "/")
	return found && Section(section).Title() != ""
}

func diagnoseStopped(row ResultRow, trace traceSummary, progress string) Diagnosis {
	if row.ProtectedFilesChanged {
		return Diagnosis{CauseTestEdit, clipReason(row.Reason)}
	}
	reason := firstNonEmpty(trace.endReason, row.Reason)
	switch reason {
	case "tool_parse_exhausted", "no_tool_call":
		if strings.Contains(row.Reason, toolcall.ErrNoToolCalls.Error()) {
			return Diagnosis{CauseGaveUp, "stopped calling tools; " + progress}
		}
		return Diagnosis{CauseBadCall, clipReason(row.Reason)}
	case "tool_error":
		return Diagnosis{CauseToolCrash, trace.lastTool + ": " + clipReason(row.Reason)}
	case "loop_detected":
		if trace.lastLoop == "patch_thrash" || trace.patchBroken() {
			return Diagnosis{CauseEditTool, progress}
		}
		return Diagnosis{CauseLoop, strings.ReplaceAll(trace.lastLoop, "_", " ") + "; " + progress}
	case "tool_rounds_exhausted":
		if trace.patchBroken() {
			return Diagnosis{CauseEditTool, progress}
		}
		return Diagnosis{CauseRounds, progress}
	case "verify_exhausted":
		return Diagnosis{CauseVisibleTests, progress}
	}
	return Diagnosis{CauseHarness, clipReason(firstNonEmpty(row.Reason, reason, string(row.Outcome)))}
}

func describeProgress(trace traceSummary) string {
	parts := []string{fmt.Sprintf("round %d", trace.rounds)}
	if t := trace.tools["patch"]; t != nil && t.failed > 0 {
		parts = append(parts, fmt.Sprintf("%d of %d patches rejected", t.failed, t.calls))
	}
	if trace.verifyFailed > 0 {
		parts = append(parts, fmt.Sprintf("visible tests failed %dx", trace.verifyFailed))
	}
	if trace.lastTool != "" {
		status := "ok"
		if !trace.lastOK {
			status = "failed"
		}
		parts = append(parts, fmt.Sprintf("last call %s (%s)", trace.lastTool, status))
	}
	return strings.Join(parts, "; ")
}

var (
	goTestFailure  = regexp.MustCompile(`(?m)^\s*--- FAIL: (\S+)`)
	pyTestFailure  = regexp.MustCompile(`(?m)^(?:FAIL|ERROR): (\S+)`)
	goCompileError = regexp.MustCompile(`(?m)^\S+\.go:\d+:\d+: .+$`)
)

// graderFailures names the hidden tests that failed.
func graderFailures(log string) string {
	var names []string
	for _, pattern := range []*regexp.Regexp{goTestFailure, pyTestFailure} {
		for _, match := range pattern.FindAllStringSubmatch(log, -1) {
			names = appendTest(names, match[1])
		}
	}
	if len(names) == 0 {
		if line := goCompileError.FindString(log); line != "" {
			return clipReason("does not compile with the hidden tests: " + line)
		}
		return "see grader.log"
	}
	const shown = 2
	if len(names) > shown {
		return fmt.Sprintf("%s and %d more", strings.Join(names[:shown], ", "), len(names)-shown)
	}
	return strings.Join(names, ", ")
}

// appendTest adds a failed test and drops the parent that only failed with it.
func appendTest(names []string, name string) []string {
	for i, have := range names {
		if have == name {
			return names
		}
		if strings.HasPrefix(name, have+"/") {
			names = append(names[:i:i], names[i+1:]...)
			break
		}
	}
	return append(names, name)
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if value != "" {
			return value
		}
	}
	return ""
}

// cellDir finds a trial's artifacts in runDir. The recorded directory is
// relative to where the run was started, so only its name is used.
func cellDir(runDir string, row ResultRow) string {
	name := path.Base(filepath.ToSlash(strings.ReplaceAll(row.ArtifactDir, `\`, "/")))
	if row.ArtifactDir == "" {
		name = evalArtifactName(row.CellID)
	}
	return filepath.Join(runDir, "artifacts", name)
}

func loadTraceSummary(dir string) traceSummary {
	events, err := observability.ReadTrace(filepath.Join(dir, "trace.jsonl"))
	if err != nil {
		return summarizeTrace(nil)
	}
	return summarizeTrace(events)
}
