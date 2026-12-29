package eval

import (
	"bufio"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

const (
	scoreStart = "<!-- eval-results:start -->"
	scoreEnd   = "<!-- eval-results:end -->"
)

// ErrNoScoreboard means that the current directory is not in the muxon repo.
var ErrNoScoreboard = errors.New("not in the muxon repo")

// Scoreboard is the committed history of eval runs and the README table that
// is generated from it.
type Scoreboard struct {
	Log    string
	Readme string
	Checks []PreparedTask
	Tasks  []PreparedTask
}

// ScoreEntry is what one model with one set of settings scored in one run.
type ScoreEntry struct {
	RunID     string            `json:"run_id"`
	ArmID     string            `json:"arm_id"`
	StartedAt time.Time         `json:"started_at"`
	Provider  string            `json:"provider,omitempty"`
	ModelID   string            `json:"model_id"`
	Overrides map[string]string `json:"overrides,omitempty"`
	Features  map[string]bool   `json:"features,omitempty"`
	Muxon     string            `json:"muxon"`
	// Benchmark is set for a public benchmark, which has a table of its own.
	Benchmark string `json:"benchmark,omitempty"`
	// BenchmarkTasks is how many tasks the whole benchmark has, if known.
	BenchmarkTasks int `json:"benchmark_tasks,omitempty"`
	// FailedOnly marks a rerun of failed tasks. Some of those pass by luck, so
	// the table leaves these runs out.
	FailedOnly bool         `json:"failed_only,omitempty"`
	Tasks      []ScoredTask `json:"tasks"`
}

// ScoredTask is the score of one version of a task.
type ScoredTask struct {
	TaskTally
	TaskHash   string `json:"task_hash,omitempty"`
	GraderHash string `json:"grader_hash,omitempty"`
}

// OpenScoreboard finds the scoreboard of the muxon repo from its root or from
// harness/, and loads the current checks and tasks.
func OpenScoreboard() (Scoreboard, error) {
	for _, root := range []string{".", ".."} {
		small := filepath.Join(root, "evals", "small")
		readme := filepath.Join(root, "README.md")
		if !isPath(small) || !isPath(readme) {
			continue
		}
		checks, err := LoadChecks(filepath.Join(small, "*", "*.txt"))
		if err != nil {
			return Scoreboard{}, err
		}
		tasks, err := LoadTasks(filepath.Join(root, "evals", "tasks", "*.json"))
		if err != nil {
			return Scoreboard{}, err
		}
		return Scoreboard{
			Log: filepath.Join(root, "evals", "results.jsonl"), Readme: readme, Checks: checks, Tasks: tasks,
		}, nil
	}
	return Scoreboard{}, ErrNoScoreboard
}

func isPath(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

// Record adds runs to the log, skipping those it already has, and rebuilds the
// table. Without runs it only rebuilds the table.
func (s Scoreboard) Record(runs []RunRecord) error {
	var entries []ScoreEntry
	for _, run := range runs {
		entries = append(entries, scoreEntries(run)...)
	}
	return s.RecordEntries(entries)
}

// RecordEntries is Record for scores that don't come from muxon's own runner.
func (s Scoreboard) RecordEntries(newEntries []ScoreEntry) error {
	entries, err := s.load()
	if err != nil {
		return err
	}
	seen := map[string]bool{}
	for _, entry := range entries {
		seen[entry.RunID+"\x00"+entry.ArmID] = true
	}
	var added bytes.Buffer
	for _, entry := range newEntries {
		key := entry.RunID + "\x00" + entry.ArmID
		if seen[key] {
			continue
		}
		seen[key] = true
		line, err := json.Marshal(entry)
		if err != nil {
			return err
		}
		added.Write(append(line, '\n'))
		entries = append(entries, entry)
	}
	readme, err := os.ReadFile(s.Readme)
	if err != nil {
		return err
	}
	updated, err := replaceBetween(string(readme), scoreStart, scoreEnd, "\n"+s.table(entries))
	if err != nil {
		return fmt.Errorf("%s: %w", s.Readme, err)
	}
	if err := appendFile(s.Log, added.Bytes()); err != nil {
		return err
	}
	if updated == string(readme) {
		return nil
	}
	return os.WriteFile(s.Readme, []byte(updated), 0o644) //nolint:gosec // G306: the README is a public file
}

func (s Scoreboard) load() ([]ScoreEntry, error) {
	data, err := os.ReadFile(s.Log)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var entries []ScoreEntry
	reader := bufio.NewReader(bytes.NewReader(data))
	for number := 1; ; number++ {
		line, readErr := reader.ReadBytes('\n')
		if len(bytes.TrimSpace(line)) > 0 {
			var entry ScoreEntry
			if err := json.Unmarshal(line, &entry); err != nil {
				return nil, fmt.Errorf("%s line %d: %w", s.Log, number, err)
			}
			entries = append(entries, entry)
		}
		if readErr != nil {
			return entries, nil
		}
	}
}

func appendFile(path string, data []byte) (err error) {
	if len(data) == 0 {
		return nil
	}
	file, err := os.OpenFile(path, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0o644) //nolint:gosec // G302: the log is committed
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, file.Close()) }()
	_, err = file.Write(data)
	return err
}

func replaceBetween(text, start, end, body string) (string, error) {
	head, rest, ok := strings.Cut(text, start)
	if !ok {
		return "", fmt.Errorf("missing the line %s", start)
	}
	_, tail, ok := strings.Cut(rest, end)
	if !ok {
		return "", fmt.Errorf("missing the line %s", end)
	}
	return head + start + body + end + tail, nil
}

// scoreEntries splits a run by arm. Trials that a provider or grader broke are
// left out, and so is an arm without any other trial.
func scoreEntries(run RunRecord) []ScoreEntry {
	versions := taskVersions([]RunRecord{run})
	var entries []ScoreEntry
	for _, arm := range run.Header.Arms {
		entry := ScoreEntry{
			RunID: run.Header.RunID, ArmID: arm.effectiveArmID(), StartedAt: run.Header.StartedAt,
			ModelID: arm.ModelID, Overrides: arm.Overrides, Features: arm.Features,
			Muxon:      harnessVersion(run.Header),
			FailedOnly: run.Header.Rerun != nil && !run.Header.Rerun.All,
		}
		only := run
		only.Rows = nil
		for _, row := range run.Rows {
			if row.ArmID == entry.ArmID {
				only.Rows = append(only.Rows, row)
				entry.Provider = firstNonEmpty(entry.Provider, row.Provider)
			}
		}
		tallies, _ := comparableTallies([]RunRecord{only})
		for _, id := range sortedUnion(tallies, nil) {
			entry.Tasks = append(entry.Tasks, ScoredTask{
				TaskTally: tallies[id], TaskHash: versions[id].TaskHash, GraderHash: versions[id].GraderHash,
			})
		}
		if len(entry.Tasks) > 0 {
			entries = append(entries, entry)
		}
	}
	return entries
}

// scoreRow holds the newest score of each task for one model and its settings.
type scoreRow struct {
	name   string
	latest ScoreEntry
	tasks  map[string]TaskTally
}

type scoreColumn struct {
	title string
	ids   []string
}

func (s Scoreboard) table(entries []ScoreEntry) string {
	checks := []scoreColumn{{title: "All"}}
	for _, section := range Sections() {
		checks = append(checks, scoreColumn{title: string(section)})
	}
	for _, check := range s.Checks {
		checks[0].ids = append(checks[0].ids, check.Task.ID)
		i := 1 + slices.Index(Sections(), check.Task.Small.Section)
		checks[i].ids = append(checks[i].ids, check.Task.ID)
	}
	tasks := []scoreColumn{{title: "All"}}
	for _, area := range Areas() {
		tasks = append(tasks, scoreColumn{title: string(area)})
	}
	for _, task := range s.Tasks {
		tasks[0].ids = append(tasks[0].ids, task.Task.ID)
		for _, area := range task.Task.Areas {
			i := 1 + slices.Index(Areas(), area)
			tasks[i].ids = append(tasks[i].ids, task.Task.ID)
		}
	}
	var b strings.Builder
	writeScores(&b, "Small checks, by section", checks, scoreRows(entries, s.Checks))
	writeScores(&b, "Full tasks, by area", tasks, scoreRows(entries, s.Tasks))
	writeBenchmarks(&b, benchmarkRows(entries))
	return b.String() + "\n"
}

// scoreRows keeps the newest score of each current task. A score of an older
// version of a task doesn't count.
func scoreRows(entries []ScoreEntry, current []PreparedTask) []scoreRow {
	versions := map[string]TaskIdentity{}
	for _, task := range current {
		versions[task.Task.ID] = TaskIdentity{
			TaskHash: TaskContentHash(task.Task), GraderHash: GraderContentHash(task.Task, task.TaskDir),
		}
	}
	entries = slices.Clone(entries)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].StartedAt.Before(entries[j].StartedAt) })
	rows := map[string]*scoreRow{}
	for _, entry := range entries {
		if entry.FailedOnly || entry.Benchmark != "" {
			continue
		}
		for _, task := range entry.Tasks {
			if sameVersion(versions[task.TaskID], TaskIdentity{TaskHash: task.TaskHash, GraderHash: task.GraderHash}) {
				addScore(rows, scoreName(entry), entry, task.TaskTally)
			}
		}
	}
	return sortedRows(rows)
}

// benchmarkRows keeps the newest score of each task of a public benchmark.
func benchmarkRows(entries []ScoreEntry) []scoreRow {
	entries = slices.Clone(entries)
	sort.SliceStable(entries, func(i, j int) bool { return entries[i].StartedAt.Before(entries[j].StartedAt) })
	rows := map[string]*scoreRow{}
	sizes := map[string]int{}
	for _, entry := range entries {
		if entry.Benchmark == "" {
			continue
		}
		if entry.BenchmarkTasks > 0 {
			sizes[entry.Benchmark] = entry.BenchmarkTasks
		}
		for _, task := range entry.Tasks {
			addScore(rows, scoreName(entry)+" | "+tableCell(entry.Benchmark), entry, task.TaskTally)
		}
	}
	for _, row := range rows {
		row.latest.BenchmarkTasks = sizes[row.latest.Benchmark]
	}
	return sortedRows(rows)
}

func addScore(rows map[string]*scoreRow, name string, entry ScoreEntry, tally TaskTally) {
	if rows[name] == nil {
		rows[name] = &scoreRow{name: name, tasks: map[string]TaskTally{}}
	}
	rows[name].latest = entry
	rows[name].tasks[tally.TaskID] = tally
}

func sortedRows(rows map[string]*scoreRow) []scoreRow {
	sorted := make([]scoreRow, 0, len(rows))
	for _, row := range rows {
		sorted = append(sorted, *row)
	}
	sort.Slice(sorted, func(i, j int) bool { return sorted[i].name < sorted[j].name })
	return sorted
}

// scoreName is the first two cells of a row: the model with any changed
// settings, and its provider.
func scoreName(entry ScoreEntry) string {
	var settings []string
	for name, value := range entry.Overrides {
		settings = append(settings, name+"="+value)
	}
	for name, on := range entry.Features {
		if on {
			settings = append(settings, name+" on")
		} else {
			settings = append(settings, name+" off")
		}
	}
	sort.Strings(settings)
	name := entry.ModelID
	if len(settings) > 0 {
		name += " (" + strings.Join(settings, ", ") + ")"
	}
	return tableCell(name) + " | " + tableCell(entry.Provider)
}

func tableCell(text string) string {
	return strings.NewReplacer("|", `\|`, "\n", " ").Replace(text)
}

func writeScores(b *strings.Builder, title string, columns []scoreColumn, rows []scoreRow) {
	fmt.Fprintf(b, "\n**%s**\n\n", title)
	if len(rows) == 0 {
		b.WriteString("No runs yet.\n")
		return
	}
	b.WriteString("| Model | Provider |")
	for _, column := range columns {
		fmt.Fprintf(b, " %s |", column.title)
	}
	b.WriteString(" Cost per trial | Last run | muxon |\n|---|---|" + strings.Repeat("---|", len(columns)+3) + "\n")
	for _, row := range rows {
		fmt.Fprintf(b, "| %s |", row.name)
		for _, column := range columns {
			fmt.Fprintf(b, " %s |", row.score(column.ids))
		}
		total := row.total(columns[0].ids)
		fmt.Fprintf(b, " %s | %s | %s |\n", FormatUSD(total.CostUSD/float64(total.Trials)),
			row.latest.StartedAt.Format(time.DateOnly), row.latest.Muxon)
	}
}

func writeBenchmarks(b *strings.Builder, rows []scoreRow) {
	b.WriteString("\n**Public benchmarks**\n\n")
	if len(rows) == 0 {
		b.WriteString("No runs yet.\n")
		return
	}
	b.WriteString("| Model | Provider | Benchmark | Passed | Tasks run | Cost per trial | Last run | muxon |\n" + strings.Repeat("|---", 8) + "|\n")
	for _, row := range rows {
		ids := make([]string, 0, len(row.tasks))
		for id := range row.tasks {
			ids = append(ids, id)
		}
		run := fmt.Sprint(len(ids))
		if row.latest.BenchmarkTasks > 0 {
			run += fmt.Sprintf(" of %d", row.latest.BenchmarkTasks)
		}
		total := row.total(ids)
		fmt.Fprintf(b, "| %s | %s | %s | %s | %s | %s |\n", row.name, row.score(ids), run,
			FormatUSD(total.CostUSD/float64(total.Trials)), row.latest.StartedAt.Format(time.DateOnly), row.latest.Muxon)
	}
}

func (r scoreRow) total(ids []string) TaskTally {
	var total TaskTally
	for _, id := range ids {
		total.add(r.tasks[id])
	}
	return total
}

// score shows the passed trials. A star says that some of the tasks never ran.
func (r scoreRow) score(ids []string) string {
	total := r.total(ids)
	if total.Trials == 0 {
		return "–"
	}
	star := ""
	for _, id := range ids {
		if r.tasks[id].Trials == 0 {
			star = `\*`
			break
		}
	}
	return fmt.Sprintf("%.0f%% (%d/%d)%s", 100*total.rate(), total.Passed, total.Trials, star)
}
