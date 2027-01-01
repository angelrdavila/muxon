package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/eval"
)

const defaultRerunTrials = 2

var defaultOutDir = resultsDir()

// resultsDir is in the muxon home folder, so that results outlive the worktree
// that a run was started from.
func resultsDir() string {
	home, err := config.MuxonHome()
	if err != nil {
		return filepath.Join(".muxon", "eval")
	}
	return filepath.Join(home, "eval")
}

func newEvalsReportCmd() *cobra.Command {
	var outDir string
	cmd := &cobra.Command{
		Use:   "report [run...]",
		Short: "Show why runs failed, grouped by cause (default: the latest run)",
		Long: `Show why runs failed, grouped by cause. It reads saved results and calls no model.

A run is a run id, or a path to a directory that holds one or more runs.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			runs, err := eval.LoadRuns(outDir, args)
			if err != nil {
				return err
			}
			if len(args) == 0 {
				args = []string{runs[0].Header.RunID}
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), eval.FormatFailureReport(runs), rerunHint(runs, args, outDir))
			return err
		},
	}
	cmd.Flags().StringVar(&outDir, "out", defaultOutDir, "Directory for run results")
	return cmd
}

func newEvalsCompareCmd() *cobra.Command {
	var outDir string
	cmd := &cobra.Command{
		Use:   "compare <before> [after]",
		Short: "Compare two runs and say whether the difference could be luck",
		Long: `Compare two runs, task by task, and say whether the difference could be luck.
It reads saved results and calls no model. The second run defaults to the latest.

Use it for a change to muxon, a different setting, or a different model. Tasks
that only one run has, or that were edited in between, are left out.`,
		Example: `  muxdev evals rerun <before> --all   # after your change: same tasks, model and trials
  muxdev evals compare <before>`,
		Args: cobra.RangeArgs(1, 2),
		RunE: func(cmd *cobra.Command, args []string) error {
			before, err := eval.LoadRuns(outDir, args[:1])
			if err != nil {
				return err
			}
			after, err := eval.LoadRuns(outDir, args[1:])
			if err != nil {
				return err
			}
			if before[0].Header.RunID == after[0].Header.RunID {
				return errors.New("both sides are the same run")
			}
			text, err := eval.FormatComparison(before, after)
			if err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), text)
			return err
		},
	}
	cmd.Flags().StringVar(&outDir, "out", defaultOutDir, "Directory for run results")
	return cmd
}

func newEvalsTableCmd() *cobra.Command {
	var outDir string
	cmd := &cobra.Command{
		Use:   "table [run...]",
		Short: "Rebuild the results table in the README, and add saved runs to it",
		Long: `Rebuild the results table in the README from evals/results.jsonl. It calls no model.

Every run of "evals check", "run" and "rerun" is added on its own. Name runs to
add ones that are missing, such as runs from "muxon eval basket" or from another
worktree. A run is "latest", a run id, or a path to a directory that holds one
or more runs. Use it without runs after a merge or a change to a check.`,
		RunE: func(cmd *cobra.Command, args []string) error {
			board, err := eval.OpenScoreboard()
			if err != nil {
				return err
			}
			var runs []eval.RunRecord
			if len(args) > 0 {
				if len(args) == 1 && args[0] == "latest" {
					args = nil
				}
				if runs, err = eval.LoadRuns(outDir, args); err != nil {
					return err
				}
			}
			if err := board.Record(runs); err != nil {
				return err
			}
			_, err = fmt.Fprintf(cmd.OutOrStdout(), "updated %s\n", board.Readme)
			return err
		},
	}
	cmd.Flags().StringVar(&outDir, "out", defaultOutDir, "Directory for run results")
	return cmd
}

func newEvalsHarborCmd() *cobra.Command {
	var size int
	cmd := &cobra.Command{
		Use:   "harbor <job folder>",
		Short: "Add a public benchmark run by Harbor to the results table in the README",
		Long: `Add a finished Harbor job to evals/results.jsonl and to the table in the README.
It calls no model. See evals/harbor/README.md for how to run a benchmark.

The table uses the newest run of each task, so a benchmark can be run in parts.`,
		Example: `  muxdev evals harbor .muxon/harbor/<job> --benchmark-tasks 300`,
		Args:    cobra.ExactArgs(1),
		RunE: func(cmd *cobra.Command, args []string) error {
			if size < 0 {
				return errors.New("--benchmark-tasks can't be negative")
			}
			board, err := eval.OpenScoreboard()
			if err != nil {
				return err
			}
			job, err := eval.LoadHarborJob(args[0])
			if err != nil {
				return err
			}
			out := cmd.OutOrStdout()
			for _, reason := range job.LeftOut {
				if _, err := fmt.Fprintf(out, "left out %s\n", reason); err != nil {
					return err
				}
			}
			if len(job.Entries) == 0 {
				return errors.New("no trial in this job counts")
			}
			for i := range job.Entries {
				job.Entries[i].BenchmarkTasks = size
			}
			if err := board.RecordEntries(job.Entries); err != nil {
				return err
			}
			_, err = fmt.Fprintf(out, "updated %s\n", board.Readme)
			return err
		},
	}
	cmd.Flags().IntVar(&size, "benchmark-tasks", 0, "How many tasks the whole benchmark has, to show next to the score")
	return cmd
}

func newEvalsShowCmd() *cobra.Command {
	var outDir string
	var opt eval.ShowOptions
	cmd := &cobra.Command{
		Use:   "show [run] [task]",
		Short: "Show what the model was sent and what it did (default: list the latest run)",
		Long: `List the trials of a run, or print everything one trial did: each prompt, the
model's thinking and reply, each tool result, its changes, and why it passed or
failed. It reads saved results and calls no model.`,
		Example: `  muxdev evals show
  muxdev evals show latest edit/second-match --full`,
		Args: cobra.MaximumNArgs(2),
		RunE: func(cmd *cobra.Command, args []string) error {
			names := args[:min(len(args), 1)]
			if len(names) == 1 && names[0] == "latest" {
				names = nil
			}
			runs, err := eval.LoadRuns(outDir, names)
			if err != nil {
				return err
			}
			text := ""
			if len(args) < 2 {
				text = eval.FormatTrials(runs)
			} else if text, err = eval.FormatTrial(runs, args[1], opt); err != nil {
				return err
			}
			_, err = fmt.Fprint(cmd.OutOrStdout(), text)
			return err
		},
	}
	cmd.Flags().IntVar(&opt.Trial, "trial", 0, "Trial to show (default: the first that failed)")
	cmd.Flags().BoolVar(&opt.Full, "full", false, "Print long texts whole")
	cmd.Flags().StringVar(&outDir, "out", defaultOutDir, "Directory for run results")
	return cmd
}

func newEvalsRerunCmd() *cobra.Command {
	var opt evalsRunOptions
	var all bool
	cmd := &cobra.Command{
		Use:   "rerun [run...]",
		Short: "Run the tasks that failed again, with the same model (default: from the latest run)",
		Long: `Run the tasks that failed again, with the same model and settings. The report
then compares the new results with the old ones. This calls the model, so it
costs money.

Some failed tasks pass the next time by luck. To measure a change to muxon, use
--all, which repeats every task as often as before, and then "evals compare".

A run is a run id, or a path to a directory that holds one or more runs.`,
		Example: `  muxdev evals rerun
  muxdev evals rerun 20261228T165910Z-abfb4f --trials 3 --area edit`,
		RunE: func(cmd *cobra.Command, args []string) error {
			runs, err := eval.LoadRuns(opt.outDir, args)
			if err != nil {
				return err
			}
			if all && !cmd.Flags().Changed("trials") {
				opt.trials = runs[0].Header.Trials
			}
			return rerun(cmd, opt, runs, all)
		},
	}
	addRunFlags(cmd, &opt, defaultRerunTrials)
	cmd.Flags().StringVar(&opt.choice.Provider, "provider", "", "Provider, for a model that isn't listed")
	cmd.Flags().BoolVar(&all, "all", false, "Repeat the tasks that passed too")
	return cmd
}

func rerun(cmd *cobra.Command, opt evalsRunOptions, runs []eval.RunRecord, all bool) error {
	failed := eval.FailedTasks(runs)
	if all {
		failed = eval.AllTasks(runs)
	}
	opt.small = runs[0].Header.Dataset == eval.CheckDataset
	if len(failed) == 0 {
		_, err := fmt.Fprintln(cmd.OutOrStdout(), "no failed tasks to run again")
		return err
	}
	arm, err := singleArm(runs)
	if err != nil {
		return err
	}
	opt.arm = arm
	opt.choice.Model = arm.ModelID
	if opt.choice.Provider == "" {
		manifest, localErr, err := loadManifest(cmd.Context())
		if err != nil {
			return err
		}
		opt.choice.Provider, err = eval.ProviderChoice(manifest, arm.ModelID)
		if err != nil {
			if localErr != nil {
				err = fmt.Errorf("%w (%w)", err, localErr)
			}
			return fmt.Errorf("%w; for a model that isn't listed, pass --provider, --input-per-m and --output-per-m", err)
		}
	}
	opt.rerun = &eval.RerunOf{Before: failed, All: all}
	for _, run := range runs {
		opt.rerun.RunIDs = append(opt.rerun.RunIDs, run.Header.RunID)
	}
	for _, task := range failed {
		opt.taskIDs = append(opt.taskIDs, task.TaskID)
	}
	return runEvals(cmd, opt)
}

// singleArm returns the model and settings that every run used.
func singleArm(runs []eval.RunRecord) (eval.ModelSpec, error) {
	hash := ""
	var arm eval.ModelSpec
	for _, run := range runs {
		if len(run.Header.Arms) != 1 {
			return arm, errors.New("rerun needs runs with one model; use evals run --task instead")
		}
		next := eval.MatrixContentHash(run.Header.Arms)
		if hash != "" && next != hash {
			return arm, errors.New("these runs used different models or settings; rerun them separately")
		}
		hash, arm = next, run.Header.Arms[0]
	}
	return arm, nil
}

// rerunHint is the command that repeats the failed tasks of runs, with its
// likely cost.
func rerunHint(runs []eval.RunRecord, names []string, outDir string) string {
	failed := eval.FailedTasks(runs)
	if len(failed) == 0 {
		return ""
	}
	if _, err := singleArm(runs); err != nil {
		return ""
	}
	cost := 0.0
	for _, task := range failed {
		cost += task.CostUSD / float64(task.Trials) * defaultRerunTrials
	}
	args := []string{"go run ./harness/cmd/muxdev evals rerun"}
	for _, name := range names {
		args = append(args, quoteArg(name))
	}
	if outDir != defaultOutDir {
		args = append(args, "--out", quoteArg(outDir))
	}
	return fmt.Sprintf("\nRun the %d failed tasks again, %d times each, for about %s:\n  %s\n",
		len(failed), defaultRerunTrials, eval.FormatUSD(cost), strings.Join(args, " "))
}

func quoteArg(arg string) string {
	if strings.ContainsAny(arg, " \t'\"") {
		return strconv.Quote(arg)
	}
	return filepath.ToSlash(arg)
}
