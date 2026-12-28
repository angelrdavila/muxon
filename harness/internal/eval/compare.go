package eval

import (
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
)

// clearP is the chance of luck below which a comparison calls a difference real.
const clearP = 0.05

type comparedTask struct {
	id     string
	before TaskTally
	after  TaskTally
}

type comparisonSide struct {
	version string
	models  []string
	ids     []string
	broken  int
	rerun   bool
}

// FormatComparison compares two sets of saved runs, task by task, and says
// whether the difference could be luck. Only tasks whose content and hidden
// check are the same on both sides count.
func FormatComparison(before, after []RunRecord) (string, error) {
	left, right := taskVersions(before), taskVersions(after)
	leftTallies, leftSide := comparableTallies(before)
	rightTallies, rightSide := comparableTallies(after)
	var tasks []comparedTask
	var changed, unpaired []string
	for _, id := range sortedUnion(leftTallies, rightTallies) {
		b, inBefore := leftTallies[id]
		a, inAfter := rightTallies[id]
		switch {
		case !inBefore || !inAfter:
			unpaired = append(unpaired, id)
		case !sameVersion(left[id], right[id]):
			changed = append(changed, id)
		default:
			tasks = append(tasks, comparedTask{id: id, before: b, after: a})
		}
	}
	if len(tasks) == 0 {
		return "", errors.New("these runs have no finished task in common with the same content")
	}
	var b strings.Builder
	leftSide.write(&b, "before")
	rightSide.write(&b, "after")
	writeComparedTasks(&b, tasks)
	writeVerdict(&b, tasks)
	writeExcluded(&b, "ran on one side only", unpaired)
	writeExcluded(&b, "changed between the runs", changed)
	if leftSide.rerun != rightSide.rerun {
		b.WriteString("\nOne side repeats only tasks that failed before. Some of those pass the next time\nby luck, so this overstates the gain. Compare full runs before you trust it.\n")
	}
	return b.String(), nil
}

func (s comparisonSide) write(b *strings.Builder, label string) {
	fmt.Fprintf(b, "%-7s %s  %s  muxon %s\n", label, strings.Join(s.ids, ", "), strings.Join(s.models, ", "), s.version)
	if s.broken > 0 {
		fmt.Fprintf(b, "        %d runs left out: the provider or the grader failed\n", s.broken)
	}
}

func writeComparedTasks(b *strings.Builder, tasks []comparedTask) {
	b.WriteString("\n")
	for _, task := range tasks {
		mark := ""
		switch left, right := task.before.rate(), task.after.rate(); {
		case right > left:
			mark = "  better"
		case right < left:
			mark = "  WORSE"
		}
		fmt.Fprintf(b, "  %-32s %d of %d  ->  %d of %d%s\n", task.id,
			task.before.Passed, task.before.Trials, task.after.Passed, task.after.Trials, mark)
	}
}

func writeVerdict(b *strings.Builder, tasks []comparedTask) {
	var before, after TaskTally
	leftRate, rightRate := 0.0, 0.0
	for _, task := range tasks {
		before.add(task.before)
		after.add(task.after)
		leftRate += task.before.rate() / float64(len(tasks))
		rightRate += task.after.rate() / float64(len(tasks))
	}
	fmt.Fprintf(b, "\npassed  %.0f%% -> %.0f%%  (%d of %d, then %d of %d)\n", 100*leftRate, 100*rightRate,
		before.Passed, before.Trials, after.Passed, after.Trials)
	fmt.Fprintf(b, "cost    $%.4f -> $%.4f per run\n",
		before.CostUSD/float64(before.Trials), after.CostUSD/float64(after.Trials))
	p := luckChance(tasks)
	switch {
	case p < clearP && rightRate > leftRate:
		fmt.Fprintf(b, "\nBETTER. Luck alone would give a gap this big about %s of the time.\n", percent(p))
	case p < clearP && rightRate < leftRate:
		fmt.Fprintf(b, "\nWORSE. Luck alone would give a gap this big about %s of the time.\n", percent(p))
	case p < clearP:
		b.WriteString("\nMIXED. Some tasks got better and others worse.\n")
	default:
		fmt.Fprintf(b, "\nCAN'T TELL. Luck alone would give a gap this big about %s of the time.\n", percent(p))
		b.WriteString("More trials or more cases would settle it.\n")
	}
}

func writeExcluded(b *strings.Builder, why string, ids []string) {
	if len(ids) > 0 {
		fmt.Fprintf(b, "\nleft out, %s: %s\n", why, strings.Join(ids, ", "))
	}
}

func percent(p float64) string {
	if p < 0.01 {
		return "less than 1%"
	}
	return fmt.Sprintf("%.0f%%", 100*p)
}

func (t *TaskTally) add(other TaskTally) {
	t.Passed += other.Passed
	t.Trials += other.Trials
	t.CostUSD += other.CostUSD
}

func (t TaskTally) rate() float64 {
	if t.Trials == 0 {
		return 0
	}
	return float64(t.Passed) / float64(t.Trials)
}

// taskVersions maps each task to the version every run used, or to a zero
// identity when the runs disagree.
func taskVersions(runs []RunRecord) map[string]TaskIdentity {
	versions := map[string]TaskIdentity{}
	for _, run := range runs {
		for _, task := range run.Header.Tasks {
			next := TaskIdentity{TaskHash: task.TaskHash, GraderHash: task.GraderHash}
			if have, ok := versions[task.TaskID]; ok && !sameVersion(have, next) {
				next = TaskIdentity{}
			}
			versions[task.TaskID] = next
		}
	}
	return versions
}

func sameVersion(a, b TaskIdentity) bool {
	return a.TaskHash != "" && a.TaskHash == b.TaskHash && a.GraderHash == b.GraderHash
}

// comparableTallies counts the trials that say something about muxon and the
// model. A failed provider or grader says nothing about either.
func comparableTallies(runs []RunRecord) (map[string]TaskTally, comparisonSide) {
	var side comparisonSide
	kept := make([]RunRecord, 0, len(runs))
	for _, run := range runs {
		side.ids = append(side.ids, run.Header.RunID)
		side.rerun = side.rerun || run.Header.Rerun != nil && !run.Header.Rerun.All
		if version := harnessVersion(run.Header); !strings.Contains(side.version, version) {
			side.version = strings.TrimPrefix(side.version+", "+version, ", ")
		}
		rows := make([]ResultRow, 0, len(run.Rows))
		for _, row := range run.Rows {
			if !containsString(side.models, row.ModelID) {
				side.models = append(side.models, row.ModelID)
			}
			if row.Outcome == OutcomeProviderError || row.Outcome == OutcomeGraderInvalid {
				side.broken++
				continue
			}
			rows = append(rows, row)
		}
		run.Rows = rows
		kept = append(kept, run)
	}
	tallies := map[string]TaskTally{}
	for _, tally := range tallyTasks(kept) {
		tallies[tally.TaskID] = tally
	}
	return tallies, side
}

func harnessVersion(header RunHeader) string {
	version, dirty := strings.CutSuffix(header.HarnessSHA, "-dirty")
	if len(version) > 7 {
		version = version[:7]
	}
	if dirty {
		version += "+edits"
	}
	return firstNonEmpty(version, "unknown")
}

func sortedUnion(left, right map[string]TaskTally) []string {
	var ids []string
	for id := range left {
		ids = append(ids, id)
	}
	for id := range right {
		if _, ok := left[id]; !ok {
			ids = append(ids, id)
		}
	}
	sort.Strings(ids)
	return ids
}

// luckChance is the two-sided p-value of an exact stratified permutation test.
// If nothing changed, a task's passes are equally likely to fall in any of its
// trials, so the passes after the change follow a hypergeometric distribution
// per task. Their sum over the tasks is compared with the observed sum.
func luckChance(tasks []comparedTask) float64 {
	dist := []float64{1}
	observed := 0
	for _, task := range tasks {
		observed += task.after.Passed
		dist = convolve(dist, hypergeometric(task.before.Passed+task.after.Passed, task.before.Trials, task.after.Trials))
	}
	limit := dist[observed] * (1 + 1e-9)
	p := 0.0
	for _, chance := range dist {
		if chance <= limit {
			p += chance
		}
	}
	return math.Min(p, 1)
}

func convolve(a, b []float64) []float64 {
	out := make([]float64, len(a)+len(b)-1)
	for i, x := range a {
		for j, y := range b {
			out[i+j] += x * y
		}
	}
	return out
}

// hypergeometric gives the chance of each number of passes among the after
// trials, when passes of the before+after trials passed.
func hypergeometric(passes, before, after int) []float64 {
	out := make([]float64, after+1)
	total := logChoose(before+after, passes)
	for k := range out {
		if passes-k < 0 || passes-k > before {
			continue
		}
		out[k] = math.Exp(logChoose(after, k) + logChoose(before, passes-k) - total)
	}
	return out
}

func logChoose(n, k int) float64 {
	top, _ := math.Lgamma(float64(n + 1))
	left, _ := math.Lgamma(float64(k + 1))
	right, _ := math.Lgamma(float64(n - k + 1))
	return top - left - right
}
