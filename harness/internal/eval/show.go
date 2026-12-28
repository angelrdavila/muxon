package eval

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

const shownRunes = 1200

// ShowOptions picks what FormatTrial prints.
type ShowOptions struct {
	// Trial is the trial to show. Zero picks the first failed one, or else the
	// first.
	Trial int
	// Full prints long texts whole.
	Full bool
}

// FormatTrials lists the trials of saved runs.
func FormatTrials(runs []RunRecord) string {
	var b strings.Builder
	for _, run := range runs {
		fmt.Fprintf(&b, "%s  %s\n", run.Header.RunID, strings.Join(run.Header.Models, ", "))
		for _, row := range run.Rows {
			mark, why := "pass", ""
			if row.Reward != 1 {
				mark, why = "FAIL", "  "+describeFailure(run.Dir, row)
			}
			fmt.Fprintf(&b, "  %s  %-32s #%d  %5.1fs  $%.4f%s\n", mark, row.TaskID, row.Trial, row.WallS, row.CostUSD, why)
		}
	}
	return b.String()
}

func describeFailure(runDir string, row ResultRow) string {
	if unfinished(row) {
		return "did not finish: " + row.Reason
	}
	dir := cellDir(runDir, row)
	log, err := os.ReadFile(filepath.Join(dir, "grader.log")) //nolint:gosec // G304: fixed name in an operator-chosen run
	if err != nil {
		log = nil
	}
	diag := diagnose(row, loadTraceSummary(dir), string(log))
	return fmt.Sprintf("%s: %s", diag.Cause, diag.Where)
}

// FormatTrial prints everything one trial did: each prompt, each reply with the
// model's thinking, each tool result, and why it passed or failed.
func FormatTrial(runs []RunRecord, taskID string, opt ShowOptions) (string, error) {
	run, row, err := findTrial(runs, taskID, opt.Trial)
	if err != nil {
		return "", err
	}
	dir := cellDir(run.Dir, row)
	calls, err := loadCalls(dir)
	if err != nil {
		return "", err
	}
	p := trialPrinter{full: opt.Full}
	fmt.Fprintf(&p.b, "%s #%d  %s  %s\n", row.TaskID, row.Trial, row.ModelID, run.Header.RunID)
	if len(calls) == 0 {
		p.b.WriteString("\nThis run has no call log. Runs from before the log was added have only trace.jsonl.\n")
	}
	for _, call := range calls {
		p.call(call)
	}
	p.b.WriteString("\n=== result\n")
	if row.Reward == 1 {
		p.b.WriteString("passed\n")
	} else {
		fmt.Fprintf(&p.b, "FAILED  %s\n", describeFailure(run.Dir, row))
	}
	for _, name := range []string{"candidate.patch", "grader.log"} {
		data, err := os.ReadFile(filepath.Join(dir, name)) //nolint:gosec // G304: fixed names in an operator-chosen run
		if err == nil && strings.TrimSpace(string(data)) != "" {
			p.section(name, string(data))
		}
	}
	fmt.Fprintf(&p.b, "\nfiles: %s\n", dir)
	return p.b.String(), nil
}

func findTrial(runs []RunRecord, taskID string, trial int) (RunRecord, ResultRow, error) {
	var foundRun RunRecord
	var found *ResultRow
	for _, run := range runs {
		for i := range run.Rows {
			row := &run.Rows[i]
			if row.TaskID != taskID || trial > 0 && row.Trial != trial {
				continue
			}
			if found == nil || found.Reward == 1 && row.Reward != 1 {
				foundRun, found = run, row
			}
		}
	}
	if found == nil {
		return RunRecord{}, ResultRow{}, fmt.Errorf("no such trial of %q in this run", taskID)
	}
	return foundRun, *found, nil
}

type trialPrinter struct {
	b    strings.Builder
	full bool
}

func (p *trialPrinter) call(call LoggedCall) {
	fmt.Fprintf(&p.b, "\n=== call %d  %s  %.1fs  %d tokens in, %d out", call.N, call.Role, float64(call.DurationMS)/1000, call.Usage.Input, call.Usage.Output)
	if call.Usage.Cached > 0 {
		fmt.Fprintf(&p.b, ", %d cached", call.Usage.Cached)
	}
	p.b.WriteString("\n")
	for _, msg := range call.Messages {
		if msg.Role == "assistant" && call.N > 1 {
			continue
		}
		label := "sent: " + msg.Role
		if msg.Name != "" {
			label += " " + msg.Name
		}
		text := msg.Text
		for _, tool := range msg.ToolCalls {
			text += "\n" + tool.Name + " " + tool.Arguments
		}
		p.section(label, text)
	}
	if call.Reasoning != "" {
		p.section("model thinks", call.Reasoning)
	}
	if call.Text != "" {
		p.section("model says", call.Text)
	}
	for _, tool := range call.ToolCalls {
		p.section("model calls "+tool.Name, tool.Arguments)
	}
	if call.Error != "" {
		p.section("error", call.Error)
	}
}

func (p *trialPrinter) section(label, text string) {
	text = strings.TrimSpace(text)
	if runes := []rune(text); !p.full && len(runes) > shownRunes {
		text = fmt.Sprintf("%s\n... %d more characters, use --full", string(runes[:shownRunes]), len(runes)-shownRunes)
	}
	fmt.Fprintf(&p.b, "\n[%s]\n", label)
	for _, line := range strings.Split(text, "\n") {
		p.b.WriteString("  " + strings.TrimRight(line, "\r") + "\n")
	}
}
