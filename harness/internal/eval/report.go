package eval

import (
	"bufio"
	"encoding/json"
	"fmt"
	"math"
	"math/big"
	"math/rand"
	"os"
	"reflect"
	"sort"
	"strings"
)

const defaultBootstrapSamples = 1000

// ReportOptions controls descriptive run reporting.
type ReportOptions struct {
	BootstrapSamples int
}

// CompareOptions controls paired arm comparison. LeftArmID and RightArmID are
// required when the arm cannot be inferred unambiguously.
type CompareOptions struct {
	LeftArmID        string
	RightArmID       string
	Confirm          bool
	BootstrapSamples int
}

// LoadResults reads results.jsonl.
func LoadResults(path string) ([]ResultRow, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	var rows []ResultRow
	sc := bufio.NewScanner(f)
	sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var row ResultRow
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, err
		}
		rows = append(rows, row)
	}
	return rows, sc.Err()
}

// FormatReport prints legacy basket aggregates from result rows. Its output is
// always descriptive and is not a confirmatory analysis.
func FormatReport(rows []ResultRow) string {
	if len(rows) == 0 {
		return "LEGACY — DESCRIPTIVE ONLY\nno eval results\n"
	}
	return descriptiveHelperBanner(rows) + formatMetrics(rows, false)
}

// FormatGroupedReport prints one descriptive block per model and override set,
// with a repository/cluster-task bootstrap interval on mean task pass rate.
func FormatGroupedReport(rows []ResultRow) string {
	if len(rows) == 0 {
		return "LEGACY — DESCRIPTIVE ONLY\nno eval results\n"
	}
	groups := map[string][]ResultRow{}
	var keys []string
	for _, row := range rows {
		key := row.ModelID + "\x00" + overrideKey(row.Overrides)
		if _, ok := groups[key]; !ok {
			keys = append(keys, key)
		}
		groups[key] = append(groups[key], row)
	}
	sort.Strings(keys)
	var b strings.Builder
	b.WriteString(descriptiveHelperBanner(rows))
	var passed int
	var cost float64
	for _, row := range rows {
		passed += row.Reward
		cost += row.CostUSD
	}
	fmt.Fprintf(&b, "%d/%d passed   $%.3f\n\n", passed, len(rows), cost)
	for _, key := range keys {
		parts := strings.SplitN(key, "\x00", 2)
		fmt.Fprintf(&b, "%s\n", parts[0])
		if parts[1] != "" {
			fmt.Fprintf(&b, "  %s\n", parts[1])
		}
		b.WriteString(formatMetrics(groups[key], true))
		b.WriteString("\n")
	}
	return b.String()
}

func descriptiveHelperBanner(rows []ResultRow) string {
	for _, row := range rows {
		if row.SchemaVersion != ResultSchemaVersion {
			return "LEGACY — DESCRIPTIVE ONLY\n"
		}
	}
	return "DESCRIPTIVE ONLY — legacy reporting helper; not confirmatory\n"
}

// FormatRunReport reports a run using its v2 header. A schema-less header uses
// the legacy descriptive formatter; unsupported explicit schema versions fail.
func FormatRunReport(header RunHeader, rows []ResultRow, opt ReportOptions) (string, error) {
	if header.SchemaVersion == "" {
		return FormatGroupedReport(rows), nil
	}
	if header.SchemaVersion != ResultSchemaVersion {
		return "", fmt.Errorf("report run %q: unsupported result schema %q", header.RunID, header.SchemaVersion)
	}
	data, err := validateRun(header, rows)
	if err != nil {
		return "", err
	}
	return formatV2Report(data, opt), nil
}

// CompareRuns pairs arms by block, task, and replicate. Arms may come from one
// run or from disjoint arms in compatible runs sharing a block and schedule.
func CompareRuns(leftHeader RunHeader, leftRows []ResultRow, rightHeader RunHeader, rightRows []ResultRow, opt CompareOptions) (string, error) {
	if leftHeader.SchemaVersion == "" || rightHeader.SchemaVersion == "" {
		return compareLegacyRuns(leftHeader, leftRows, rightHeader, rightRows, opt)
	}
	if leftHeader.SchemaVersion != ResultSchemaVersion || rightHeader.SchemaVersion != ResultSchemaVersion {
		return "", fmt.Errorf("compare runs: incompatible result schemas %q and %q", leftHeader.SchemaVersion, rightHeader.SchemaVersion)
	}
	left, err := validateRun(leftHeader, leftRows)
	if err != nil {
		return "", fmt.Errorf("left run: %w", err)
	}
	right, err := validateRun(rightHeader, rightRows)
	if err != nil {
		return "", fmt.Errorf("right run: %w", err)
	}
	if err := compatibleRuns(left, right); err != nil {
		return "", err
	}
	if opt.Confirm {
		if err := checkConfirmationBlocks(leftHeader, rightHeader); err != nil {
			return "", err
		}
	}
	leftArm, rightArm, err := comparisonArms(leftRows, rightRows, leftHeader.RunID == rightHeader.RunID, opt)
	if err != nil {
		return "", err
	}
	pairs, err := pairTasks(left, leftArm, right, rightArm)
	if err != nil {
		if opt.Confirm {
			return "", fmt.Errorf("confirmatory comparison has an incomplete grid: %w", err)
		}
		return "", err
	}
	if opt.Confirm {
		if err := checkConfirmationGrid(left, right); err != nil {
			return "", err
		}
	}
	return formatV2Comparison(left, leftArm, right, rightArm, pairs, opt), nil
}

func compareLegacyRuns(leftHeader RunHeader, leftRows []ResultRow, rightHeader RunHeader, rightRows []ResultRow, opt CompareOptions) (string, error) {
	if opt.Confirm {
		return "", fmt.Errorf("confirmatory comparison: legacy/schema-less runs are descriptive only")
	}
	if leftHeader.SchemaVersion != "" || rightHeader.SchemaVersion != "" {
		return "", fmt.Errorf("compare runs: incompatible protocols: one run is legacy/schema-less")
	}
	for _, row := range append(append([]ResultRow(nil), leftRows...), rightRows...) {
		if row.SchemaVersion != "" {
			return "", fmt.Errorf("compare legacy runs: row %q has explicit schema %q", row.TaskID, row.SchemaVersion)
		}
	}
	return CompareRows(leftRows, rightRows), nil
}

func checkConfirmationBlocks(left, right RunHeader) error {
	if left.AnalysisRole != AnalysisRoleConfirmation || right.AnalysisRole != AnalysisRoleConfirmation {
		return fmt.Errorf("confirmatory comparison: both blocks require analysis role %q", AnalysisRoleConfirmation)
	}
	if !left.Frozen || !right.Frozen {
		return fmt.Errorf("confirmatory comparison: both blocks must be frozen")
	}
	return nil
}

func checkConfirmationGrid(left, right *runData) error {
	issues := confirmationIssues(left)
	if left.header.RunID != right.header.RunID {
		issues = append(issues, confirmationIssues(right)...)
	}
	if len(issues) > 0 {
		return fmt.Errorf("confirmatory comparison: %s", strings.Join(issues, "; "))
	}
	return nil
}

// FormatRunComparison is an alias for CompareRuns for formatting-oriented CLI
// callers.
func FormatRunComparison(leftHeader RunHeader, leftRows []ResultRow, rightHeader RunHeader, rightRows []ResultRow, opt CompareOptions) (string, error) {
	return CompareRuns(leftHeader, leftRows, rightHeader, rightRows, opt)
}

type metricTally struct {
	n         int
	reward    float64
	cost      float64
	tokens    float64
	wall      float64
	esc       int
	malformed int
	salvaged  int
	loops     int
	rounds    int
	timeouts  int
}

func tallyRows(rows []ResultRow) metricTally {
	var tally metricTally
	tally.n = len(rows)
	for _, row := range rows {
		tally.reward += float64(row.Reward)
		tally.cost += row.CostUSD
		tally.tokens += float64(row.InputTokens + row.OutputTokens)
		tally.wall += row.WallS
		tally.malformed += row.MalformedToolCalls
		tally.salvaged += row.SalvagedToolCalls
		tally.rounds += row.ToolRounds
		if row.Escalations > 0 {
			tally.esc++
		}
		if row.LoopsDetected > 0 {
			tally.loops++
		}
		if row.TimeoutHit {
			tally.timeouts++
		}
	}
	return tally
}

func formatMetrics(rows []ResultRow, withCI bool) string {
	tally := tallyRows(rows)
	if tally.n == 0 {
		return "no eval results\n"
	}
	passRate := observedPassRate(rows)
	ci := ""
	if withCI {
		low, high := BootstrapPassRate(rows, defaultBootstrapSamples, 1)
		ci = fmt.Sprintf("  (95%% CI %.3f-%.3f)", low, high)
	}
	malformed, salvage := tally.toolRates()
	var b strings.Builder
	writeMetric(&b, "passed", fmt.Sprintf("%d/%d", int(tally.reward), tally.n))
	writeMetric(&b, "pass rate", fmt.Sprintf("%.3f%s", passRate, ci))
	writeMetric(&b, "total cost", fmt.Sprintf("$%.3f", tally.cost))
	writeMetric(&b, "cost / pass", perPass(tally.reward, tally.cost, "%.4f"))
	writeMetric(&b, "tokens / pass", perPass(tally.reward, tally.tokens, "%.1f"))
	writeMetric(&b, "time / task", fmt.Sprintf("%.2fs", tally.wall/float64(tally.n)))
	writeMetric(&b, "timeouts", fmt.Sprintf("%.3f", float64(tally.timeouts)/float64(tally.n)))
	writeMetric(&b, "escalations", fmt.Sprintf("%.3f", float64(tally.esc)/float64(tally.n)))
	writeMetric(&b, "malformed", fmt.Sprintf("%.3f", malformed))
	writeMetric(&b, "salvage", fmt.Sprintf("%.3f", salvage))
	writeMetric(&b, "loops", fmt.Sprintf("%.3f", float64(tally.loops)/float64(tally.n)))
	return b.String()
}

func (t metricTally) toolRates() (malformed, salvage float64) {
	if t.rounds == 0 {
		return 0, 0
	}
	return float64(t.malformed) / float64(t.rounds), float64(t.salvaged) / float64(t.rounds)
}

func perPass(reward, total float64, spec string) string {
	if reward <= 0 {
		return "n/a"
	}
	return fmt.Sprintf(spec, total/reward)
}

func writeMetric(b *strings.Builder, label, value string) {
	fmt.Fprintf(b, "  %-16s %s\n", label, value)
}

type cellKey struct {
	armID  string
	taskID string
	trial  int
}

type runData struct {
	header        RunHeader
	rows          []ResultRow
	arms          []string
	tasks         []TaskIdentity
	rowsByArm     map[string][]ResultRow
	cells         map[cellKey]ResultRow
	declaredTasks bool
	declaredArms  bool
}

func validateRun(header RunHeader, rows []ResultRow) (*runData, error) {
	if err := validateRunHeader(header); err != nil {
		return nil, err
	}
	taskIndexes, err := indexTasks(header)
	if err != nil {
		return nil, err
	}
	arms, armSet, err := indexArms(header)
	if err != nil {
		return nil, err
	}
	data := &runData{
		header:        header,
		rows:          append([]ResultRow(nil), rows...),
		arms:          arms,
		tasks:         append([]TaskIdentity(nil), header.Tasks...),
		rowsByArm:     map[string][]ResultRow{},
		cells:         map[cellKey]ResultRow{},
		declaredTasks: len(header.Tasks) > 0,
		declaredArms:  len(header.Arms) > 0,
	}
	for index, row := range rows {
		if err := validateRowIdentity(header, index, row); err != nil {
			return nil, err
		}
		if err := data.validateRowSchedule(index, row, taskIndexes, armSet); err != nil {
			return nil, err
		}
		if err := validateRowOutcome(header, row); err != nil {
			return nil, err
		}
		if err := data.addRow(row, taskIndexes, armSet); err != nil {
			return nil, err
		}
	}
	data.completeTasks()
	sort.Strings(data.arms)
	return data, nil
}

func validateRunHeader(header RunHeader) error {
	if header.SchemaVersion != ResultSchemaVersion {
		return fmt.Errorf("run %q: expected schema %q, got %q", header.RunID, ResultSchemaVersion, header.SchemaVersion)
	}
	if header.RunID == "" {
		return fmt.Errorf("v2 run has an empty run id")
	}
	if header.BlockID == "" {
		return fmt.Errorf("run %q has an empty block id", header.RunID)
	}
	if header.Trials <= 0 {
		return fmt.Errorf("run %q has invalid trials %d", header.RunID, header.Trials)
	}
	return nil
}

func indexTasks(header RunHeader) (map[string]int, error) {
	indexes := map[string]int{}
	for index, task := range header.Tasks {
		if task.TaskID == "" {
			return nil, fmt.Errorf("run %q has a task with an empty id", header.RunID)
		}
		if _, exists := indexes[task.TaskID]; exists {
			return nil, fmt.Errorf("run %q has duplicate task %q in its schedule", header.RunID, task.TaskID)
		}
		indexes[task.TaskID] = index
	}
	return indexes, nil
}

func indexArms(header RunHeader) ([]string, map[string]bool, error) {
	var arms []string
	set := map[string]bool{}
	for _, arm := range header.Arms {
		armID := arm.effectiveArmID()
		if armID == "" {
			return nil, nil, fmt.Errorf("run %q has an arm with an empty id", header.RunID)
		}
		if set[armID] {
			return nil, nil, fmt.Errorf("run %q has duplicate arm %q in its header", header.RunID, armID)
		}
		set[armID] = true
		arms = append(arms, armID)
	}
	return arms, set, nil
}

func validateRowIdentity(header RunHeader, index int, row ResultRow) error {
	if row.SchemaVersion != ResultSchemaVersion {
		return fmt.Errorf("run %q row %d task %q: expected schema %q, got %q", header.RunID, index, row.TaskID, ResultSchemaVersion, row.SchemaVersion)
	}
	if row.RunID != header.RunID {
		return fmt.Errorf("run %q row %d has mismatched run id %q", header.RunID, index, row.RunID)
	}
	if row.BlockID != header.BlockID {
		return fmt.Errorf("run %q row %d has mismatched block id %q", header.RunID, index, row.BlockID)
	}
	if row.ArmID == "" || row.TaskID == "" || row.Trial <= 0 {
		return fmt.Errorf("run %q row %d has incomplete cell identity block=%q arm=%q task=%q trial=%d", header.RunID, index, row.BlockID, row.ArmID, row.TaskID, row.Trial)
	}
	if row.Trial > header.Trials {
		return fmt.Errorf("run %q row %d task %q trial %d exceeds scheduled trials %d", header.RunID, index, row.TaskID, row.Trial, header.Trials)
	}
	return nil
}

func (d *runData) validateRowSchedule(index int, row ResultRow, taskIndexes map[string]int, armSet map[string]bool) error {
	if d.declaredTasks {
		taskIndex, ok := taskIndexes[row.TaskID]
		if !ok {
			return fmt.Errorf("run %q row %d has unscheduled task %q", d.header.RunID, index, row.TaskID)
		}
		if err := compatibleTaskIdentity(d.tasks[taskIndex], row); err != nil {
			return fmt.Errorf("run %q task %q: %w", d.header.RunID, row.TaskID, err)
		}
	}
	if d.declaredArms && !armSet[row.ArmID] {
		return fmt.Errorf("run %q row %d has undeclared arm %q", d.header.RunID, index, row.ArmID)
	}
	return nil
}

func validateRowOutcome(header RunHeader, row ResultRow) error {
	if !knownOutcome(row.Outcome) {
		return fmt.Errorf("run %q task %q trial %d has unknown outcome %q", header.RunID, row.TaskID, row.Trial, row.Outcome)
	}
	if row.Reward != 0 && row.Reward != 1 {
		return fmt.Errorf("run %q task %q trial %d has non-binary reward %d", header.RunID, row.TaskID, row.Trial, row.Reward)
	}
	if row.Outcome == OutcomeSolved && (row.Reward != 1 || !row.ValidScored) {
		return fmt.Errorf("run %q task %q trial %d has inconsistent solved outcome, reward, and validity", header.RunID, row.TaskID, row.Trial)
	}
	if row.Outcome != OutcomeSolved && row.Reward != 0 {
		return fmt.Errorf("run %q task %q trial %d gives reward %d to non-solved outcome %q", header.RunID, row.TaskID, row.Trial, row.Reward, row.Outcome)
	}
	return nil
}

func (d *runData) addRow(row ResultRow, taskIndexes map[string]int, armSet map[string]bool) error {
	key := cellKey{armID: row.ArmID, taskID: row.TaskID, trial: row.Trial}
	if _, exists := d.cells[key]; exists {
		return fmt.Errorf("run %q has duplicate cell block=%q arm=%q task=%q trial=%d", d.header.RunID, row.BlockID, row.ArmID, row.TaskID, row.Trial)
	}
	d.cells[key] = row
	d.rowsByArm[row.ArmID] = append(d.rowsByArm[row.ArmID], row)
	if !armSet[row.ArmID] {
		armSet[row.ArmID] = true
		d.arms = append(d.arms, row.ArmID)
	}
	if d.declaredTasks {
		return nil
	}
	if _, exists := taskIndexes[row.TaskID]; !exists {
		taskIndexes[row.TaskID] = len(d.tasks)
		d.tasks = append(d.tasks, TaskIdentity{TaskID: row.TaskID, Repository: row.Repository, Cluster: row.Cluster, Stratum: row.Stratum})
	}
	return nil
}

// completeTasks sorts inferred tasks, or fills gaps in declared identities from
// the first matching row.
func (d *runData) completeTasks() {
	if !d.declaredTasks {
		sort.Slice(d.tasks, func(i, j int) bool { return d.tasks[i].TaskID < d.tasks[j].TaskID })
		return
	}
	for index := range d.tasks {
		for _, row := range d.rows {
			if row.TaskID == d.tasks[index].TaskID {
				fillTaskIdentity(&d.tasks[index], row)
				break
			}
		}
	}
}

func knownOutcome(outcome Outcome) bool {
	switch outcome {
	case OutcomeSolved, OutcomeUnsolved, OutcomeAgentLimit, OutcomeTimeout, OutcomeCancelled,
		OutcomeProviderError, OutcomeRuntimeError, OutcomeGraderInvalid, OutcomeBudgetStopped, OutcomeNotRun:
		return true
	default:
		return false
	}
}

func compatibleTaskIdentity(task TaskIdentity, row ResultRow) error {
	if task.Repository != "" && row.Repository != "" && task.Repository != row.Repository {
		return fmt.Errorf("repository %q does not match row repository %q", task.Repository, row.Repository)
	}
	if task.Cluster != "" && row.Cluster != "" && task.Cluster != row.Cluster {
		return fmt.Errorf("cluster %q does not match row cluster %q", task.Cluster, row.Cluster)
	}
	if task.Stratum != "" && row.Stratum != "" && task.Stratum != row.Stratum {
		return fmt.Errorf("stratum %q does not match row stratum %q", task.Stratum, row.Stratum)
	}
	return nil
}

func fillTaskIdentity(task *TaskIdentity, row ResultRow) {
	if task.Repository == "" {
		task.Repository = row.Repository
	}
	if task.Cluster == "" {
		task.Cluster = row.Cluster
	}
	if task.Stratum == "" {
		task.Stratum = row.Stratum
	}
}

func sameTask(left, right TaskIdentity) bool {
	left.Areas, right.Areas = nil, nil
	return reflect.DeepEqual(left, right)
}

func compatibleRuns(left, right *runData) error {
	if left.header.Dataset != right.header.Dataset || left.header.DatasetVersion != right.header.DatasetVersion {
		return fmt.Errorf("compare runs: incompatible datasets %q@%q and %q@%q", left.header.Dataset, left.header.DatasetVersion, right.header.Dataset, right.header.DatasetVersion)
	}
	if left.header.BlockID != right.header.BlockID {
		return fmt.Errorf("compare runs: incompatible blocks %q and %q", left.header.BlockID, right.header.BlockID)
	}
	if left.header.AnalysisVersion != right.header.AnalysisVersion {
		return fmt.Errorf("compare runs: incompatible analysis protocols %q and %q", left.header.AnalysisVersion, right.header.AnalysisVersion)
	}
	if left.header.Trials != right.header.Trials {
		return fmt.Errorf("compare runs: incompatible replicate schedules %d and %d", left.header.Trials, right.header.Trials)
	}
	if left.header.BootstrapSeed != right.header.BootstrapSeed {
		return fmt.Errorf("compare runs: incompatible bootstrap seeds %d and %d", left.header.BootstrapSeed, right.header.BootstrapSeed)
	}
	if !left.declaredTasks || !right.declaredTasks {
		return fmt.Errorf("compare runs: both v2 headers must declare the task/replicate schedule")
	}
	if len(left.tasks) != len(right.tasks) {
		return fmt.Errorf("compare runs: incompatible task schedules have %d and %d tasks", len(left.tasks), len(right.tasks))
	}
	for index := range left.tasks {
		if !sameTask(left.tasks[index], right.tasks[index]) {
			return fmt.Errorf("compare runs: incompatible task schedule at position %d: %+v and %+v", index, left.tasks[index], right.tasks[index])
		}
	}
	return nil
}

func comparisonArms(leftRows, rightRows []ResultRow, sameRun bool, opt CompareOptions) (string, string, error) {
	leftArms := resultArmIDs(leftRows)
	rightArms := resultArmIDs(rightRows)
	leftArm := opt.LeftArmID
	rightArm := opt.RightArmID
	if leftArm != "" && !containsString(leftArms, leftArm) {
		return "", "", fmt.Errorf("compare runs: left arm %q has no result rows", leftArm)
	}
	if rightArm != "" && !containsString(rightArms, rightArm) {
		return "", "", fmt.Errorf("compare runs: right arm %q has no result rows", rightArm)
	}
	if sameRun && leftArm == "" && rightArm == "" && equalStrings(leftArms, rightArms) && len(leftArms) == 2 {
		leftArm, rightArm = leftArms[0], leftArms[1]
	}
	if leftArm == "" {
		if len(leftArms) != 1 {
			return "", "", fmt.Errorf("compare runs: ambiguous left arm among %s; set LeftArmID", formatStrings(leftArms))
		}
		leftArm = leftArms[0]
	}
	if rightArm == "" {
		if len(rightArms) != 1 {
			return "", "", fmt.Errorf("compare runs: ambiguous right arm among %s; set RightArmID", formatStrings(rightArms))
		}
		rightArm = rightArms[0]
	}
	if leftArm == rightArm {
		return "", "", fmt.Errorf("compare runs: arms must be disjoint, got %q on both sides", leftArm)
	}
	return leftArm, rightArm, nil
}

func resultArmIDs(rows []ResultRow) []string {
	set := map[string]bool{}
	for _, row := range rows {
		set[row.ArmID] = true
	}
	arms := make([]string, 0, len(set))
	for arm := range set {
		arms = append(arms, arm)
	}
	sort.Strings(arms)
	return arms
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

func equalStrings(left, right []string) bool {
	if len(left) != len(right) {
		return false
	}
	for index := range left {
		if left[index] != right[index] {
			return false
		}
	}
	return true
}

func formatStrings(values []string) string {
	if len(values) == 0 {
		return "[]"
	}
	return fmt.Sprintf("[%s]", strings.Join(values, ", "))
}

type pairedTask struct {
	identity  TaskIdentity
	leftRows  []ResultRow
	rightRows []ResultRow
	leftMean  float64
	rightMean float64
}

func pairTasks(left *runData, leftArm string, right *runData, rightArm string) ([]pairedTask, error) {
	pairs := make([]pairedTask, 0, len(left.tasks))
	for _, task := range left.tasks {
		pair := pairedTask{identity: task}
		var leftReward, rightReward int
		for trial := 1; trial <= left.header.Trials; trial++ {
			leftRow, leftOK := left.cells[cellKey{armID: leftArm, taskID: task.TaskID, trial: trial}]
			rightRow, rightOK := right.cells[cellKey{armID: rightArm, taskID: task.TaskID, trial: trial}]
			if !leftOK || !rightOK {
				return nil, fmt.Errorf("pairing: missing cell block=%q task=%q trial=%d (left arm %q present=%t, right arm %q present=%t)", left.header.BlockID, task.TaskID, trial, leftArm, leftOK, rightArm, rightOK)
			}
			pair.leftRows = append(pair.leftRows, leftRow)
			pair.rightRows = append(pair.rightRows, rightRow)
			leftReward += leftRow.Reward
			rightReward += rightRow.Reward
		}
		pair.leftMean = float64(leftReward) / float64(left.header.Trials)
		pair.rightMean = float64(rightReward) / float64(right.header.Trials)
		pairs = append(pairs, pair)
	}
	if len(pairs) == 0 {
		return nil, fmt.Errorf("pairing: no shared task/replicate cells")
	}
	return pairs, nil
}

func confirmationIssues(data *runData) []string {
	header := data.header
	var issues []string
	if !data.declaredTasks || !data.declaredArms {
		issues = append(issues, fmt.Sprintf("run %q lacks a declared task and arm grid", header.RunID))
	}
	if !header.Complete {
		issues = append(issues, fmt.Sprintf("run %q is marked incomplete", header.RunID))
	}
	if !header.CostComplete {
		issues = append(issues, fmt.Sprintf("run %q has incomplete cost accounting", header.RunID))
	}
	if header.StoppedReason != "" {
		issues = append(issues, fmt.Sprintf("run %q stopped for %q", header.RunID, header.StoppedReason))
	}
	expected := len(data.tasks) * header.Trials * len(data.arms)
	if header.ExpectedCells != expected {
		issues = append(issues, fmt.Sprintf("run %q scheduled count %d does not match declared grid %d", header.RunID, header.ExpectedCells, expected))
	}
	if header.TerminalCells != expected || len(data.rows) != expected {
		issues = append(issues, fmt.Sprintf("run %q terminal counts header=%d rows=%d do not match expected %d", header.RunID, header.TerminalCells, len(data.rows), expected))
	}
	attempted, valid, invalid := rowReconciliation(data.rows)
	if header.AttemptedCells != attempted {
		issues = append(issues, fmt.Sprintf("run %q attempted count %d does not match rows %d", header.RunID, header.AttemptedCells, attempted))
	}
	if header.ValidScoredCells != valid {
		issues = append(issues, fmt.Sprintf("run %q valid-scored count %d does not match rows %d", header.RunID, header.ValidScoredCells, valid))
	}
	if header.InvalidCells != invalid {
		issues = append(issues, fmt.Sprintf("run %q invalid count %d does not match rows %d", header.RunID, header.InvalidCells, invalid))
	}
	return append(issues, cellIssues(data)...)
}

func cellIssues(data *runData) []string {
	header := data.header
	var issues []string
	for _, task := range data.tasks {
		for _, arm := range data.arms {
			for trial := 1; trial <= header.Trials; trial++ {
				row, ok := data.cells[cellKey{armID: arm, taskID: task.TaskID, trial: trial}]
				if !ok {
					issues = append(issues, fmt.Sprintf("run %q is missing arm=%q task=%q trial=%d", header.RunID, arm, task.TaskID, trial))
					continue
				}
				switch row.Outcome {
				case OutcomeCancelled, OutcomeBudgetStopped, OutcomeNotRun, OutcomeGraderInvalid:
					issues = append(issues, fmt.Sprintf("run %q arm=%q task=%q trial=%d has confirmation-blocking outcome %q", header.RunID, arm, task.TaskID, trial, row.Outcome))
				}
				if row.Attempted && (!row.UsageComplete || !row.CostComplete) {
					issues = append(issues, fmt.Sprintf("run %q arm=%q task=%q trial=%d has incomplete usage or cost", header.RunID, arm, task.TaskID, trial))
				}
			}
		}
	}
	return issues
}

func rowReconciliation(rows []ResultRow) (attempted, valid, invalid int) {
	for _, row := range rows {
		if row.Attempted {
			attempted++
		}
		if row.ValidScored {
			valid++
		}
		if row.Outcome == OutcomeRuntimeError || row.Outcome == OutcomeGraderInvalid {
			invalid++
		}
	}
	return attempted, valid, invalid
}

func formatV2Report(data *runData, opt ReportOptions) string {
	header := data.header
	attempted, valid, invalid := rowReconciliation(data.rows)
	terminal := len(data.rows)
	unscheduled := max(header.ExpectedCells-terminal, 0)
	complete := header.Complete && header.CostComplete && header.StoppedReason == "" && header.ExpectedCells == terminal
	var b strings.Builder
	if complete {
		b.WriteString("DESCRIPTIVE ONLY — ordinary run report; no confirmatory claim\n")
	} else {
		b.WriteString("DESCRIPTIVE ONLY — INCOMPLETE DEBUGGING EVIDENCE; no confirmatory claim\n")
	}
	fmt.Fprintf(&b, "run %s\nblock %s\ndataset %s@%s\nschema %s\nanalysis %s version=%s frozen=%t\n", header.RunID, header.BlockID, header.Dataset, header.DatasetVersion, header.SchemaVersion, header.AnalysisRole, header.AnalysisVersion, header.Frozen)
	fmt.Fprintf(&b, "harness %s\nmanifest %s\ncomplete %t\ncost_complete %t\n", header.HarnessSHA, header.ManifestHash, header.Complete, header.CostComplete)
	fmt.Fprintf(&b, "dataset_hash %s\nmatrix_hash %s\nharness_dirty %s\n", header.DatasetHash, header.MatrixHash, header.HarnessDirtyHash)
	if header.GraderVersion != "" || header.ContainerImage != "" {
		fmt.Fprintf(&b, "grader_version %s\ncontainer_image %s\n", header.GraderVersion, header.ContainerImage)
	}
	if header.Environment.GoVersion != "" {
		fmt.Fprintf(&b, "environment os=%s arch=%s go=%s python=%s\n", header.Environment.OS, header.Environment.Arch, header.Environment.GoVersion, header.Environment.PythonVersion)
	}
	if header.ArtifactRoot != "" {
		fmt.Fprintf(&b, "artifacts %s\n", header.ArtifactRoot)
	}
	fmt.Fprintf(&b, "scheduled %d\nterminal %d\nattempted %d\nvalid_scored %d\ninvalid %d\ncancelled %d\nunscheduled %d\n", header.ExpectedCells, terminal, attempted, valid, invalid, outcomeCount(data.rows, OutcomeCancelled), unscheduled)
	writeOutcomeCounts(&b, data.rows)
	writeReconciliationWarnings(&b, data, attempted, valid, invalid)
	writeArtifactWarnings(&b, data.rows)
	for _, arm := range data.arms {
		writeArmReport(&b, data, arm, opt)
	}
	writeTrialRows(&b, data)
	return b.String()
}

func writeArtifactWarnings(b *strings.Builder, rows []ResultRow) {
	for _, state := range ValidateArtifacts(rows) {
		fmt.Fprintf(b, "artifact_warning cell=%s dir=%s missing=%s unreadable=%s\n",
			state.CellID, state.Dir, strings.Join(state.Missing, ","), strings.Join(state.Unreadable, ","))
	}
}

func writeOutcomeCounts(b *strings.Builder, rows []ResultRow) {
	b.WriteString("outcomes:\n")
	for _, outcome := range []Outcome{OutcomeSolved, OutcomeUnsolved, OutcomeAgentLimit, OutcomeTimeout, OutcomeCancelled, OutcomeProviderError, OutcomeRuntimeError, OutcomeGraderInvalid, OutcomeBudgetStopped, OutcomeNotRun} {
		fmt.Fprintf(b, "  %s %d\n", outcome, outcomeCount(rows, outcome))
	}
}

func outcomeCount(rows []ResultRow, outcome Outcome) int {
	count := 0
	for _, row := range rows {
		if row.Outcome == outcome {
			count++
		}
	}
	return count
}

func writeReconciliationWarnings(b *strings.Builder, data *runData, attempted, valid, invalid int) {
	header := data.header
	var warnings []string
	if header.TerminalCells != len(data.rows) {
		warnings = append(warnings, fmt.Sprintf("header terminal=%d rows=%d", header.TerminalCells, len(data.rows)))
	}
	if header.AttemptedCells != attempted {
		warnings = append(warnings, fmt.Sprintf("header attempted=%d rows=%d", header.AttemptedCells, attempted))
	}
	if header.ValidScoredCells != valid {
		warnings = append(warnings, fmt.Sprintf("header valid_scored=%d rows=%d", header.ValidScoredCells, valid))
	}
	if header.InvalidCells != invalid {
		warnings = append(warnings, fmt.Sprintf("header invalid=%d rows=%d", header.InvalidCells, invalid))
	}
	if len(warnings) > 0 {
		fmt.Fprintf(b, "reconciliation_warning %s\n", strings.Join(warnings, "; "))
	}
}

type taskValue struct {
	identity TaskIdentity
	value    float64
}

func writeArmReport(b *strings.Builder, data *runData, arm string, opt ReportOptions) {
	rows := data.rowsByArm[arm]
	scheduled := len(data.tasks) * data.header.Trials
	values := make([]taskValue, 0, len(data.tasks))
	var solved int
	for _, task := range data.tasks {
		reward := 0
		for trial := 1; trial <= data.header.Trials; trial++ {
			if row, ok := data.cells[cellKey{armID: arm, taskID: task.TaskID, trial: trial}]; ok {
				reward += row.Reward
			}
		}
		solved += reward
		values = append(values, taskValue{identity: task, value: float64(reward) / float64(data.header.Trials)})
	}
	passRate := meanTaskValues(values)
	samples := bootstrapSamples(opt.BootstrapSamples)
	low, high := clusterBootstrap(values, samples, data.header.BootstrapSeed)
	fmt.Fprintf(b, "\narm %s\n", arm)
	writeArmConfiguration(b, data.header, arm, rows)
	fmt.Fprintf(b, "  scheduled %d\n  terminal %d\n  tasks %d\n  trials_per_task %d\n  solved_trials %d\n", scheduled, len(rows), len(data.tasks), data.header.Trials, solved)
	fmt.Fprintf(b, "  pass_rate %.6f (mean within task, then across tasks; missing cells=0)\n", passRate)
	fmt.Fprintf(b, "  pass_rate_95_ci %.6f-%.6f\n", low, high)
	fmt.Fprintf(b, "  bootstrap clusters=%d samples=%d seed=%d\n", taskClusterCount(values), samples, data.header.BootstrapSeed)
	writeCostMetrics(b, rows, data.header.CostComplete, solved)
	writeUsageMetrics(b, rows, solved)
	writeOperationalMetrics(b, rows)
}

func writeArmConfiguration(b *strings.Builder, header RunHeader, armID string, rows []ResultRow) {
	for _, arm := range header.Arms {
		if arm.effectiveArmID() != armID {
			continue
		}
		fmt.Fprintf(b, "  model %s\n", arm.ModelID)
		if len(arm.Overrides) > 0 {
			fmt.Fprintf(b, "  overrides %s\n", overrideKey(arm.Overrides))
		}
		if len(arm.Features) > 0 {
			fmt.Fprintf(b, "  features %s\n", featureKey(arm.Features))
		}
		return
	}
	if len(rows) > 0 {
		fmt.Fprintf(b, "  model %s\n", rows[0].ModelID)
		if len(rows[0].Overrides) > 0 {
			fmt.Fprintf(b, "  overrides %s\n", overrideKey(rows[0].Overrides))
		}
	}
}

func meanTaskValues(values []taskValue) float64 {
	if len(values) == 0 {
		return 0
	}
	total := 0.0
	for _, value := range values {
		total += value.value
	}
	return total / float64(len(values))
}

type costSummary struct {
	total      float64
	present    int
	missing    int
	incomplete int
}

func summarizeCost(rows []ResultRow, selectCost func(ResultRow) *float64) costSummary {
	var summary costSummary
	for _, row := range rows {
		if cost := selectCost(row); cost != nil {
			summary.total += *cost
			summary.present++
		} else {
			summary.missing++
		}
		if !row.CostComplete {
			summary.incomplete++
		}
	}
	return summary
}

func (s costSummary) known(rows int, headerComplete bool) bool {
	return rows > 0 && headerComplete && s.present == rows && s.incomplete == 0
}

func (s costSummary) format(label string, rows int, headerComplete bool) string {
	if s.known(rows, headerComplete) {
		return fmt.Sprintf("%s $%.3f", label, s.total)
	}
	return fmt.Sprintf("%s unknown total (recorded subtotal $%.3f; present=%d/%d; incomplete_rows=%d)", label, s.total, s.present, rows, s.incomplete)
}

func (s costSummary) perPass(label string, rows int, headerComplete bool, solved int) string {
	if solved == 0 {
		return label + " n/a"
	}
	if !s.known(rows, headerComplete) {
		return label + " unknown"
	}
	return fmt.Sprintf("%s $%.4f", label, s.total/float64(solved))
}

func writeCostMetrics(b *strings.Builder, rows []ResultRow, headerComplete bool, solved int) {
	list := summarizeCost(rows, func(row ResultRow) *float64 { return row.ListCostUSD })
	invoice := summarizeCost(rows, func(row ResultRow) *float64 { return row.InvoiceCostUSD })
	fmt.Fprintf(b, "  %s\n", list.format("list_cost", len(rows), headerComplete))
	fmt.Fprintf(b, "  %s\n", invoice.format("invoice_cost", len(rows), headerComplete))
	fmt.Fprintf(b, "  %s\n", list.perPass("list_cost_per_pass", len(rows), headerComplete, solved))
	fmt.Fprintf(b, "  %s\n", invoice.perPass("invoice_cost_per_pass", len(rows), headerComplete, solved))
}

func writeUsageMetrics(b *strings.Builder, rows []ResultRow, solved int) {
	var input, output, cached, incomplete int
	for _, row := range rows {
		input += row.InputTokens
		output += row.OutputTokens
		cached += row.CachedTokens
		if !row.UsageComplete {
			incomplete++
		}
	}
	complete := len(rows) > 0 && incomplete == 0
	writeTokenMetric := func(label string, value int) {
		if complete {
			fmt.Fprintf(b, "  %s %d\n", label, value)
			return
		}
		fmt.Fprintf(b, "  %s unknown total (recorded subtotal %d; incomplete_rows=%d/%d)\n", label, value, incomplete, len(rows))
	}
	writeTokenMetric("tokens", input+output)
	writeTokenMetric("input_tokens", input)
	writeTokenMetric("output_tokens", output)
	writeTokenMetric("cached_tokens", cached)
	if solved == 0 {
		b.WriteString("  tokens_per_pass n/a\n")
	} else if !complete {
		b.WriteString("  tokens_per_pass unknown\n")
	} else {
		fmt.Fprintf(b, "  tokens_per_pass %.1f\n", float64(input+output)/float64(solved))
	}
}

func writeOperationalMetrics(b *strings.Builder, rows []ResultRow) {
	var wall, escalations, escalationCells, rounds, malformed, salvaged, loops, loopCells, timeoutHits int
	var wallSeconds float64
	for _, row := range rows {
		wallSeconds += row.WallS
		escalations += row.Escalations
		if row.Escalations > 0 {
			escalationCells++
		}
		rounds += row.ToolRounds
		malformed += row.MalformedToolCalls
		salvaged += row.SalvagedToolCalls
		loops += row.LoopsDetected
		if row.LoopsDetected > 0 {
			loopCells++
		}
		if row.TimeoutHit {
			timeoutHits++
		}
	}
	wall = len(rows)
	fmt.Fprintf(b, "  wall_time_s %.3f\n", wallSeconds)
	writeCellRate(b, "wall_time_per_trial_s", wallSeconds, wall, "s")
	fmt.Fprintf(b, "  tool_rounds %d\n", rounds)
	fmt.Fprintf(b, "  escalations %d\n", escalations)
	writeCellRate(b, "escalation_cell_rate", float64(escalationCells), wall, "")
	writeCountRate(b, "malformed", malformed, rounds)
	writeCountRate(b, "salvage", salvaged, rounds)
	fmt.Fprintf(b, "  loops_detected %d\n", loops)
	writeCellRate(b, "loop_cell_rate", float64(loopCells), wall, "")
	fmt.Fprintf(b, "  timeout_hits %d\n", timeoutHits)
}

func writeCellRate(b *strings.Builder, label string, total float64, cells int, suffix string) {
	if cells == 0 {
		fmt.Fprintf(b, "  %s n/a\n", label)
		return
	}
	fmt.Fprintf(b, "  %s %.6f%s\n", label, total/float64(cells), suffix)
}

func writeCountRate(b *strings.Builder, label string, count, rounds int) {
	if rounds == 0 {
		fmt.Fprintf(b, "  %s %d rate=n/a\n", label, count)
		return
	}
	fmt.Fprintf(b, "  %s %d rate=%.6f\n", label, count, float64(count)/float64(rounds))
}

func writeTrialRows(b *strings.Builder, data *runData) {
	b.WriteString("\ncells:\n")
	for _, arm := range data.arms {
		for _, task := range data.tasks {
			for trial := 1; trial <= data.header.Trials; trial++ {
				row, ok := data.cells[cellKey{armID: arm, taskID: task.TaskID, trial: trial}]
				if !ok {
					fmt.Fprintf(b, "  arm=%s task=%s trial=%d MISSING\n", arm, task.TaskID, trial)
					continue
				}
				fmt.Fprintf(b, "  arm=%s task=%s trial=%d outcome=%s reward=%d valid_scored=%t attempted=%t", arm, task.TaskID, trial, row.Outcome, row.Reward, row.ValidScored, row.Attempted)
				if row.ArtifactDir != "" {
					fmt.Fprintf(b, " artifact=%s", row.ArtifactDir)
				}
				b.WriteString("\n")
			}
		}
	}
}

func formatV2Comparison(left *runData, leftArm string, right *runData, rightArm string, pairs []pairedTask, opt CompareOptions) string {
	var b strings.Builder
	if opt.Confirm {
		b.WriteString("CONFIRMATORY — explicit confirmation of a frozen, complete, compatible block\n")
	} else if left.header.Complete && right.header.Complete && left.header.CostComplete && right.header.CostComplete {
		b.WriteString("DESCRIPTIVE ONLY — confirmation was not requested\n")
	} else {
		b.WriteString("DESCRIPTIVE ONLY — INCOMPLETE DEBUGGING EVIDENCE; confirmation was not requested\n")
	}
	fmt.Fprintf(&b, "block %s\ndataset %s@%s\nleft_arm %s run=%s\nright_arm %s run=%s\ntasks %d\ntrials_per_task %d\n", left.header.BlockID, left.header.Dataset, left.header.DatasetVersion, leftArm, left.header.RunID, rightArm, right.header.RunID, len(pairs), left.header.Trials)
	leftValues := make([]taskValue, 0, len(pairs))
	rightValues := make([]taskValue, 0, len(pairs))
	differences := make([]taskValue, 0, len(pairs))
	for _, pair := range pairs {
		leftValues = append(leftValues, taskValue{identity: pair.identity, value: pair.leftMean})
		rightValues = append(rightValues, taskValue{identity: pair.identity, value: pair.rightMean})
		differences = append(differences, taskValue{identity: pair.identity, value: pair.leftMean - pair.rightMean})
	}
	difference := meanTaskValues(differences)
	samples := bootstrapSamples(opt.BootstrapSamples)
	low, high := clusterBootstrap(differences, samples, left.header.BootstrapSeed)
	fmt.Fprintf(&b, "left_pass_rate %.6f\nright_pass_rate %.6f\npaired_difference %.6f (left-right; mean within task)\n", meanTaskValues(leftValues), meanTaskValues(rightValues), difference)
	fmt.Fprintf(&b, "paired_difference_95_ci %.6f-%.6f\n", low, high)
	fmt.Fprintf(&b, "bootstrap clusters=%d samples=%d seed=%d\n", taskClusterCount(differences), samples, left.header.BootstrapSeed)
	if left.header.Trials == 1 {
		bothPass, bothFail, leftOnly, rightOnly := mcnemarCells(pairs)
		fmt.Fprintf(&b, "pairs %d\nboth_pass %d\nboth_fail %d\nleft_only_pass %d\nright_only_pass %d\nmcnemar_p %.4f\n", len(pairs), bothPass, bothFail, leftOnly, rightOnly, exactMcNemar(rightOnly, leftOnly))
	} else {
		b.WriteString("mcnemar_p n/a (repeated trials retain per-trial rows and use paired task means)\n")
	}
	b.WriteString("task_means:\n")
	for _, pair := range pairs {
		fmt.Fprintf(&b, "  task=%s left=%.6f right=%.6f difference=%.6f\n", pair.identity.TaskID, pair.leftMean, pair.rightMean, pair.leftMean-pair.rightMean)
	}
	b.WriteString("paired_cells:\n")
	for _, pair := range pairs {
		for index := range pair.leftRows {
			leftRow := pair.leftRows[index]
			rightRow := pair.rightRows[index]
			fmt.Fprintf(&b, "  task=%s trial=%d left_reward=%d right_reward=%d left_outcome=%s right_outcome=%s\n", pair.identity.TaskID, leftRow.Trial, leftRow.Reward, rightRow.Reward, leftRow.Outcome, rightRow.Outcome)
		}
	}
	return b.String()
}

func mcnemarCells(pairs []pairedTask) (bothPass, bothFail, leftOnly, rightOnly int) {
	for _, pair := range pairs {
		leftPass := pair.leftMean == 1
		rightPass := pair.rightMean == 1
		switch {
		case leftPass && rightPass:
			bothPass++
		case pair.leftMean == 0 && pair.rightMean == 0:
			bothFail++
		case leftPass && pair.rightMean == 0:
			leftOnly++
		case pair.leftMean == 0 && rightPass:
			rightOnly++
		}
	}
	return bothPass, bothFail, leftOnly, rightOnly
}

func bootstrapSamples(samples int) int {
	if samples <= 0 {
		return defaultBootstrapSamples
	}
	if samples < 2 {
		return 2
	}
	return samples
}

// BootstrapPassRate resamples repository/cluster groups, falling back to tasks,
// and returns the 2.5 and 97.5 percentiles of mean per-task reward. Trials inside
// a task are averaged and never pooled as independent attempts.
func BootstrapPassRate(rows []ResultRow, samples int, seed int64) (low, high float64) {
	if len(rows) == 0 {
		return 0, 0
	}
	return clusterBootstrap(observedTaskValues(rows), samples, seed)
}

func observedTaskValues(rows []ResultRow) []taskValue {
	type aggregate struct {
		identity TaskIdentity
		reward   int
		trials   int
	}
	byTask := map[string]*aggregate{}
	for _, row := range rows {
		entry := byTask[row.TaskID]
		if entry == nil {
			entry = &aggregate{identity: TaskIdentity{TaskID: row.TaskID, Repository: row.Repository, Cluster: row.Cluster, Stratum: row.Stratum}}
			byTask[row.TaskID] = entry
		}
		entry.reward += row.Reward
		entry.trials++
	}
	values := make([]taskValue, 0, len(byTask))
	for _, entry := range byTask {
		values = append(values, taskValue{identity: entry.identity, value: float64(entry.reward) / float64(entry.trials)})
	}
	sort.Slice(values, func(i, j int) bool { return values[i].identity.TaskID < values[j].identity.TaskID })
	return values
}

func observedPassRate(rows []ResultRow) float64 {
	return meanTaskValues(observedTaskValues(rows))
}

func taskCluster(identity TaskIdentity) string {
	if identity.Cluster != "" {
		return "cluster:" + identity.Cluster
	}
	if identity.Repository != "" {
		return "repository:" + identity.Repository
	}
	return "task:" + identity.TaskID
}

func taskClusterCount(values []taskValue) int {
	clusters := map[string]bool{}
	for _, value := range values {
		clusters[taskCluster(value.identity)] = true
	}
	return len(clusters)
}

func clusterBootstrap(values []taskValue, samples int, seed int64) (low, high float64) {
	if len(values) == 0 {
		return 0, 0
	}
	byCluster := map[string][]float64{}
	for _, value := range values {
		cluster := taskCluster(value.identity)
		byCluster[cluster] = append(byCluster[cluster], value.value)
	}
	clusters := make([]string, 0, len(byCluster))
	for cluster := range byCluster {
		clusters = append(clusters, cluster)
	}
	sort.Strings(clusters)
	samples = bootstrapSamples(samples)
	rng := rand.New(rand.NewSource(seed))
	means := make([]float64, samples)
	for index := range samples {
		total := 0.0
		count := 0
		for range len(clusters) {
			cluster := clusters[rng.Intn(len(clusters))]
			for _, value := range byCluster[cluster] {
				total += value
				count++
			}
		}
		means[index] = total / float64(count)
	}
	return bootstrapPercentiles(means)
}

func bootstrapPercentiles(means []float64) (low, high float64) {
	sort.Float64s(means)
	samples := len(means)
	lowIndex := int(math.Floor(0.025 * float64(samples)))
	highIndex := int(math.Ceil(0.975*float64(samples))) - 1
	if lowIndex < 0 {
		lowIndex = 0
	}
	if highIndex >= samples {
		highIndex = samples - 1
	}
	if highIndex < lowIndex {
		highIndex = lowIndex
	}
	return means[lowIndex], means[highIndex]
}

// CompareRows prints a legacy descriptive paired comparison. Repeated trials
// are averaged within task and never majority-collapsed into a binary pass.
func CompareRows(a, b []ResultRow) string {
	rows := append(append([]ResultRow(nil), a...), b...)
	var out strings.Builder
	out.WriteString(descriptiveHelperBanner(rows))
	left := legacyTaskValues(a)
	right := legacyTaskValues(b)
	keysMap := map[string]bool{}
	for key := range left {
		keysMap[key] = true
	}
	for key := range right {
		keysMap[key] = true
	}
	keys := make([]string, 0, len(keysMap))
	for key := range keysMap {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	var pairs []pairedTask
	unpaired := 0
	for _, key := range keys {
		leftValue, leftOK := left[key]
		rightValue, rightOK := right[key]
		if !leftOK || !rightOK {
			unpaired++
			continue
		}
		pairs = append(pairs, pairedTask{
			identity:  leftValue.identity,
			leftRows:  leftValue.rows,
			rightRows: rightValue.rows,
			leftMean:  leftValue.mean,
			rightMean: rightValue.mean,
		})
	}
	differences := make([]taskValue, 0, len(pairs))
	binary := len(pairs) > 0
	for _, pair := range pairs {
		differences = append(differences, taskValue{identity: pair.identity, value: pair.leftMean - pair.rightMean})
		if len(pair.leftRows) != 1 || len(pair.rightRows) != 1 {
			binary = false
		}
	}
	fmt.Fprintf(&out, "pairs %d\nunpaired %d\npaired_difference %.6f\n", len(pairs), unpaired, meanTaskValues(differences))
	low, high := clusterBootstrap(differences, defaultBootstrapSamples, 1)
	fmt.Fprintf(&out, "paired_difference_95_ci %.6f-%.6f\n", low, high)
	if binary {
		bothPass, bothFail, leftOnly, rightOnly := mcnemarCells(pairs)
		fmt.Fprintf(&out, "both_pass %d\nboth_fail %d\na_only_pass %d\nb_only_pass %d\nmcnemar_p %.4f\n", bothPass, bothFail, leftOnly, rightOnly, exactMcNemar(rightOnly, leftOnly))
		for _, pair := range pairs {
			switch {
			case pair.leftMean == 1 && pair.rightMean == 0:
				fmt.Fprintf(&out, "  %s 1 -> 0\n", pair.identity.TaskID)
			case pair.leftMean == 0 && pair.rightMean == 1:
				fmt.Fprintf(&out, "  %s 0 -> 1\n", pair.identity.TaskID)
			}
		}
	} else {
		out.WriteString("mcnemar_p n/a (requires one binary outcome per independent task)\n")
	}
	return out.String()
}

type legacyValue struct {
	identity TaskIdentity
	rows     []ResultRow
	mean     float64
}

func legacyTaskValues(rows []ResultRow) map[string]legacyValue {
	type aggregate struct {
		rows   []ResultRow
		reward int
	}
	aggregates := map[string]*aggregate{}
	identities := map[string]TaskIdentity{}
	for _, row := range rows {
		key := row.TaskID + "\x00" + row.ModelID + "\x00" + overrideKey(row.Overrides)
		entry := aggregates[key]
		if entry == nil {
			entry = &aggregate{}
			aggregates[key] = entry
			identities[key] = TaskIdentity{TaskID: row.TaskID, Repository: row.Repository, Cluster: row.Cluster, Stratum: row.Stratum}
		}
		entry.rows = append(entry.rows, row)
		entry.reward += row.Reward
	}
	values := map[string]legacyValue{}
	for key, entry := range aggregates {
		values[key] = legacyValue{identity: identities[key], rows: entry.rows, mean: float64(entry.reward) / float64(len(entry.rows))}
	}
	return values
}

func exactMcNemar(b, c int) float64 {
	n := b + c
	if n == 0 {
		return 1
	}
	k := b
	if c < k {
		k = c
	}
	num := new(big.Int)
	for i := 0; i <= k; i++ {
		num.Add(num, binom(n, i))
	}
	den := new(big.Int).Lsh(big.NewInt(1), uint(n))
	rat := new(big.Rat).SetFrac(num, den)
	rat.Mul(rat, big.NewRat(2, 1))
	if rat.Cmp(big.NewRat(1, 1)) > 0 {
		return 1
	}
	value, _ := rat.Float64()
	return value
}

func binom(n, k int) *big.Int {
	if k < 0 || k > n {
		return big.NewInt(0)
	}
	if k > n-k {
		k = n - k
	}
	result := big.NewInt(1)
	for i := 1; i <= k; i++ {
		result.Mul(result, big.NewInt(int64(n-k+i)))
		result.Div(result, big.NewInt(int64(i)))
	}
	return result
}
