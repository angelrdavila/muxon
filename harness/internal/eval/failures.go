package eval

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	reportFile   = "report.txt"
	maxToolLines = 5
)

// RunRecord is one saved run.
type RunRecord struct {
	Dir    string
	Header RunHeader
	Rows   []ResultRow
}

// TaskTally counts the finished trials of one task.
type TaskTally struct {
	TaskID  string  `json:"task_id"`
	Passed  int     `json:"passed"`
	Trials  int     `json:"trials"`
	CostUSD float64 `json:"cost_usd,omitempty"`
}

// RerunOf records which runs a rerun repeats, and how its tasks did there.
type RerunOf struct {
	RunIDs []string `json:"run_ids"`
	// All means that passed tasks were repeated too.
	All    bool        `json:"all,omitempty"`
	Before []TaskTally `json:"before"`
}

// LoadRuns loads runs by id from outputDir, or by path. A path can hold several
// runs, at any depth. With no names it loads the latest run of outputDir.
func LoadRuns(outputDir string, names []string) ([]RunRecord, error) {
	if len(names) == 0 {
		id, err := LatestRunID(outputDir)
		if err != nil {
			return nil, err
		}
		names = []string{id}
	}
	var runs []RunRecord
	seen := map[string]bool{}
	for _, name := range names {
		dir := filepath.Join(outputDir, "runs", name)
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			dir = name
		}
		dirs, err := findRunDirs(dir)
		if err != nil {
			return nil, fmt.Errorf("run %s: %w", name, err)
		}
		for _, dir := range dirs {
			run, err := loadRun(dir)
			if err != nil {
				return nil, err
			}
			if !seen[run.Header.RunID] {
				seen[run.Header.RunID] = true
				runs = append(runs, run)
			}
		}
	}
	return runs, nil
}

func findRunDirs(root string) ([]string, error) {
	var dirs []string
	err := filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !entry.IsDir() {
			return nil
		}
		if _, err := os.Stat(filepath.Join(path, "run.json")); err != nil {
			return nil
		}
		if _, err := os.Stat(filepath.Join(path, "results.jsonl")); err == nil {
			dirs = append(dirs, path)
		}
		return filepath.SkipDir
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, errors.New("not found")
	}
	if err == nil && len(dirs) == 0 {
		err = errors.New("no finished trials")
	}
	return dirs, err
}

func loadRun(dir string) (RunRecord, error) {
	header, err := LoadRunHeader(filepath.Join(dir, "run.json"))
	if err != nil {
		return RunRecord{}, fmt.Errorf("run %s: %w", dir, err)
	}
	rows, err := LoadResults(filepath.Join(dir, "results.jsonl"))
	if err != nil {
		return RunRecord{}, fmt.Errorf("run %s: %w", dir, err)
	}
	return RunRecord{Dir: dir, Header: header, Rows: rows}, nil
}

// AllTasks returns every task that finished a trial, in task order.
func AllTasks(runs []RunRecord) []TaskTally { return tallyTasks(runs) }

// FailedTasks returns the tasks with at least one failed trial, in task order.
// Trials that never ran or were cancelled don't count.
func FailedTasks(runs []RunRecord) []TaskTally {
	var failed []TaskTally
	for _, tally := range tallyTasks(runs) {
		if tally.Passed < tally.Trials {
			failed = append(failed, tally)
		}
	}
	return failed
}

func tallyTasks(runs []RunRecord) []TaskTally {
	index := map[string]int{}
	var tallies []TaskTally
	for _, run := range runs {
		for _, row := range run.Rows {
			if unfinished(row) {
				continue
			}
			i, ok := index[row.TaskID]
			if !ok {
				i = len(tallies)
				index[row.TaskID] = i
				tallies = append(tallies, TaskTally{TaskID: row.TaskID})
			}
			tallies[i].Trials++
			tallies[i].Passed += row.Reward
			tallies[i].CostUSD += row.CostUSD
		}
	}
	sort.SliceStable(tallies, func(i, j int) bool { return tallies[i].TaskID < tallies[j].TaskID })
	return tallies
}

type failedTrial struct {
	row  ResultRow
	diag Diagnosis
	dir  string
}

type failureSummary struct {
	passed   int
	total    int
	skipped  int
	cost     float64
	models   []string
	byCause  map[Cause][]failedTrial
	tools    map[string]*toolTally
	areaPass map[Area]int
	areaRuns map[Area]int
	sections map[Section]TaskTally
}

func summarizeFailures(runs []RunRecord) failureSummary {
	s := failureSummary{
		byCause: map[Cause][]failedTrial{}, tools: map[string]*toolTally{},
		areaPass: map[Area]int{}, areaRuns: map[Area]int{},
		sections: map[Section]TaskTally{},
	}
	for _, run := range runs {
		areas := map[string][]Area{}
		for _, task := range run.Header.Tasks {
			areas[task.TaskID] = task.Areas
		}
		for _, row := range run.Rows {
			s.addTrial(run.Dir, row, areas[row.TaskID])
		}
	}
	return s
}

func (s *failureSummary) addTrial(runDir string, row ResultRow, areas []Area) {
	s.cost += row.CostUSD
	if !containsString(s.models, row.ModelID) {
		s.models = append(s.models, row.ModelID)
	}
	dir := cellDir(runDir, row)
	trace := loadTraceSummary(dir)
	for name, tally := range trace.tools {
		if s.tools[name] == nil {
			s.tools[name] = newToolTally()
		}
		s.tools[name].add(tally)
	}
	if unfinished(row) {
		s.skipped++
		return
	}
	s.total++
	s.passed += row.Reward
	for _, area := range areas {
		s.areaRuns[area]++
		s.areaPass[area] += row.Reward
	}
	if isCheck(row) {
		name, _, _ := strings.Cut(row.TaskID, "/")
		tally := s.sections[Section(name)]
		tally.add(TaskTally{Passed: row.Reward, Trials: 1, CostUSD: row.CostUSD})
		s.sections[Section(name)] = tally
	}
	if row.Reward == 1 {
		return
	}
	log, err := os.ReadFile(filepath.Join(dir, "grader.log")) //nolint:gosec // G304: fixed name in an operator-chosen run
	if err != nil {
		log = nil
	}
	diag := diagnose(row, trace, string(log))
	s.byCause[diag.Cause] = append(s.byCause[diag.Cause], failedTrial{row: row, diag: diag, dir: dir})
}

// FormatFailureReport groups the failed trials of runs by cause.
func FormatFailureReport(runs []RunRecord) string {
	s := summarizeFailures(runs)
	var b strings.Builder
	fmt.Fprintf(&b, "%d of %d runs passed  %s  %s\n", s.passed, s.total, strings.Join(s.models, ", "), FormatUSD(s.cost))
	if s.skipped > 0 {
		fmt.Fprintf(&b, "%d more did not finish: the run was cancelled or its budget ran out\n", s.skipped)
	}
	s.writeSections(&b)
	s.writeCauses(&b)
	s.writeTools(&b)
	s.writeAreas(&b)
	writeReruns(&b, runs)
	return b.String()
}

func (s *failureSummary) writeCauses(b *strings.Builder) {
	if len(s.byCause) == 0 {
		return
	}
	causes := make([]Cause, 0, len(s.byCause))
	for cause := range s.byCause {
		causes = append(causes, cause)
	}
	sort.Slice(causes, func(i, j int) bool {
		if left, right := len(s.byCause[causes[i]]), len(s.byCause[causes[j]]); left != right {
			return left > right
		}
		return causes[i] < causes[j]
	})
	b.WriteString("\nWHY RUNS FAILED\n")
	for _, cause := range causes {
		fmt.Fprintf(b, "\n%s: %d\n  %s\n", cause, len(s.byCause[cause]), causeHints[cause])
		for _, trial := range s.byCause[cause] {
			fmt.Fprintf(b, "  - %s #%d  %s\n", trial.row.TaskID, trial.row.Trial, trial.diag.Where)
			if !isCheck(trial.row) {
				fmt.Fprintf(b, "    %s\n", trial.dir)
			}
		}
	}
}

func (s *failureSummary) writeTools(b *strings.Builder) {
	var names []string
	for name, tally := range s.tools {
		if tally.failed > 0 {
			names = append(names, name)
		}
	}
	if len(names) == 0 {
		return
	}
	sort.Slice(names, func(i, j int) bool {
		if left, right := s.tools[names[i]].failed, s.tools[names[j]].failed; left != right {
			return left > right
		}
		return names[i] < names[j]
	})
	b.WriteString("\nTOOL CALLS THAT FAILED, passed runs included\n")
	for _, name := range names[:min(maxToolLines, len(names))] {
		tally := s.tools[name]
		fmt.Fprintf(b, "  %-10s %d of %d%s\n", name, tally.failed, tally.calls, commonError(tally.errors))
	}
}

func commonError(errs map[string]int) string {
	best := ""
	for text, n := range errs {
		if best == "" || n > errs[best] || n == errs[best] && text < best {
			best = text
		}
	}
	if best == "" {
		return ""
	}
	return fmt.Sprintf("  mostly: %s (%d)", best, errs[best])
}

func (s *failureSummary) writeSections(b *strings.Builder) {
	if len(s.sections) == 0 {
		return
	}
	b.WriteString("\nPASSED BY SECTION\n")
	for _, section := range Sections() {
		if tally := s.sections[section]; tally.Trials > 0 {
			fmt.Fprintf(b, "  %-8s %d of %-3d %s\n", section, tally.Passed, tally.Trials, section.Title())
		}
	}
}

// FormatUSD prints an amount with enough digits for small ones.
func FormatUSD(amount float64) string {
	if amount == 0 {
		return "$0"
	}
	if amount < 0.1 {
		return fmt.Sprintf("$%.4f", amount)
	}
	return fmt.Sprintf("$%.2f", amount)
}

func (s *failureSummary) writeAreas(b *strings.Builder) {
	if len(s.areaRuns) == 0 {
		return
	}
	b.WriteString("\nPASSED BY AREA\n")
	for _, area := range Areas() {
		if n := s.areaRuns[area]; n > 0 {
			fmt.Fprintf(b, "  %-10s %d of %d\n", area, s.areaPass[area], n)
		}
	}
}

func writeReruns(b *strings.Builder, runs []RunRecord) {
	for _, run := range runs {
		if run.Header.Rerun == nil {
			continue
		}
		now := map[string]TaskTally{}
		for _, tally := range tallyTasks([]RunRecord{run}) {
			now[tally.TaskID] = tally
		}
		fmt.Fprintf(b, "\nCOMPARED WITH %s\n", strings.Join(run.Header.Rerun.RunIDs, ", "))
		if !run.Header.Rerun.All {
			b.WriteString("  Some failed tasks pass the next time by luck, so this is not proof of a fix.\n")
		}
		for _, before := range run.Header.Rerun.Before {
			after := now[before.TaskID]
			fmt.Fprintf(b, "  %-24s was %d of %d, now %d of %d  %s\n", before.TaskID,
				before.Passed, before.Trials, after.Passed, after.Trials, rerunVerdict(after))
		}
	}
}

func rerunVerdict(after TaskTally) string {
	switch {
	case after.Trials == 0:
		return "did not finish"
	case after.Passed == after.Trials:
		return "passes now"
	case after.Passed == 0:
		return "still fails"
	default:
		return "goes either way"
	}
}

// SaveFailureReport writes the failure report of one run next to its results
// and returns it.
func SaveFailureReport(run RunRecord) (string, error) {
	text := FormatFailureReport([]RunRecord{run})
	if err := os.WriteFile(filepath.Join(run.Dir, reportFile), []byte(text), 0o600); err != nil {
		return text, fmt.Errorf("save report: %w", err)
	}
	return text, nil
}
