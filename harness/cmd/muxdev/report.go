package main

import (
	"errors"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/eval"
)

const defaultRerunTrials = 2

var defaultOutDir = filepath.Join(".muxon", "eval")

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

func newEvalsRerunCmd() *cobra.Command {
	var opt evalsRunOptions
	cmd := &cobra.Command{
		Use:   "rerun [run...]",
		Short: "Run only the tasks that failed, with the same model (default: from the latest run)",
		Long: `Run only the tasks that failed, with the same model. The report then compares
the new results with the old ones. This calls the model, so it costs money.

A run is a run id, or a path to a directory that holds one or more runs.`,
		Example: `  muxdev evals rerun
  muxdev evals rerun 20261228T165910Z-abfb4f --trials 3 --area edit`,
		RunE: func(cmd *cobra.Command, args []string) error {
			runs, err := eval.LoadRuns(opt.outDir, args)
			if err != nil {
				return err
			}
			return rerunFailed(cmd, opt, runs)
		},
	}
	addRunFlags(cmd, &opt, defaultRerunTrials)
	cmd.Flags().StringVar(&opt.choice.Provider, "provider", "", "Provider, for a model that isn't listed")
	return cmd
}

func rerunFailed(cmd *cobra.Command, opt evalsRunOptions, runs []eval.RunRecord) error {
	failed := eval.FailedTasks(runs)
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
		manifest, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		opt.choice.Provider, err = eval.ProviderChoice(manifest, arm.ModelID)
		if err != nil {
			return fmt.Errorf("%w; for a model that isn't listed, pass --provider, --input-per-m and --output-per-m", err)
		}
	}
	opt.rerun = &eval.RerunOf{Before: failed}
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
	return fmt.Sprintf("\nRun the %d failed tasks again, %d times each, for about $%.2f:\n  %s\n",
		len(failed), defaultRerunTrials, cost, strings.Join(args, " "))
}

func quoteArg(arg string) string {
	if strings.ContainsAny(arg, " \t'\"") {
		return strconv.Quote(arg)
	}
	return filepath.ToSlash(arg)
}
