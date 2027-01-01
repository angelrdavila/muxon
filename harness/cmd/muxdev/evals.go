package main

import (
	"errors"
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/eval"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

type evalsRunOptions struct {
	choice      eval.ModelChoice
	tasks       string
	taskIDs     []string
	areas       []string
	trials      int
	concurrency int
	budgetUSD   float64
	outDir      string
	arm         eval.ModelSpec
	rerun       *eval.RerunOf
	small       bool
	sections    []string
	settings    map[string]string
	off         []string
}

func newEvalsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "evals",
		Short: "Test muxon with a real model; opens a menu without a subcommand",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMenu(cmd)
		},
	}
	cmd.AddCommand(newEvalsCheckCmd(), newEvalsRunCmd(), newEvalsRerunCmd(), newEvalsReportCmd(), newEvalsShowCmd(), newEvalsCompareCmd(), newEvalsTableCmd(), newEvalsHarborCmd(), newEvalsModelsCmd())
	return cmd
}

func newEvalsCheckCmd() *cobra.Command {
	opt := evalsRunOptions{small: true}
	var list bool
	cmd := &cobra.Command{
		Use:   "check",
		Short: "Run small, cheap checks of one section of muxon with a real model",
		Long: `Run small, cheap checks of one section of muxon with a real model.

Each check starts in the middle of a session, gives the model a few turns, and
grades the result with code. Use them after a change to one part of muxon. They
don't show whether muxon finishes whole tasks; "evals run" does.

The model edits and runs code on this machine without a sandbox.`,
		Example: `  muxdev evals check --list
  muxdev evals check --provider deepinfra --model qwen3-9b --section edit
  muxdev evals check --provider ollama --model qwen2.5:7b --section edit
  muxdev evals check --provider deepinfra --model qwen3-9b --check edit/second-match --trials 5
  muxdev evals check --provider deepinfra --model qwen3-9b --section edit --set edit_format=udiff`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			if list {
				return listChecks(cmd, opt)
			}
			if opt.choice.Provider == "" {
				return errors.New(`required flag(s) "provider" not set`)
			}
			if opt.choice.Provider == router.OllamaProvider && !cmd.Flags().Changed("concurrency") {
				opt.concurrency = 1
			}
			return runEvals(cmd, opt)
		},
	}
	addSharedRunFlags(cmd, &opt, runDefaults{trials: 3, concurrency: checkConcurrency, budgetUSD: 1})
	addModelFlags(cmd, &opt)
	addSettingFlags(cmd, &opt)
	flags := cmd.Flags()
	flags.StringSliceVar(&opt.sections, "section", nil, "Run only this section: "+eval.SectionNames()+"; repeat for more")
	flags.StringSliceVar(&opt.taskIDs, "check", nil, "Run only the check with this id; repeat for more")
	flags.BoolVar(&list, "list", false, "List the checks and exit")
	return cmd
}

func listChecks(cmd *cobra.Command, opt evalsRunOptions) error {
	checks, err := selectTasks(opt)
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	section := eval.Section("")
	for _, check := range checks {
		if next := check.Task.Small.Section; next != section {
			section = next
			_, _ = fmt.Fprintf(out, "%s: %s\n", section, section.Title())
		}
		_, _ = fmt.Fprintf(out, "  %s\n", check.Task.ID)
	}
	return nil
}

func newEvalsRunCmd() *cobra.Command {
	var opt evalsRunOptions
	cmd := &cobra.Command{
		Use:   "run",
		Short: "Run the eval tasks with one model from one provider",
		Long: `Run the eval tasks with one model from one provider.

The model edits and runs code on this machine without a sandbox. Use a machine
you can afford to lose, such as a disposable VM.`,
		Example: `  muxdev evals run --provider anthropic --model claude-haiku-5-5
  muxdev evals run --provider deepinfra --model qwen4-35b --area edit
  muxdev evals run --provider deepinfra --model qwen4-35b --trials 3
  muxdev evals run --provider opencode-go --model opencode-go-kimi --tasks 'evals/tasks/muxon-*.json'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runEvals(cmd, opt)
		},
	}
	addRunFlags(cmd, &opt, 1)
	addModelFlags(cmd, &opt)
	addSettingFlags(cmd, &opt)
	flags := cmd.Flags()
	flags.StringSliceVar(&opt.taskIDs, "task", nil, "Run only the task with this id; repeat for more")
	_ = cmd.MarkFlagRequired("provider")
	return cmd
}

// localTimeoutFactor gives models on this machine more time per trial.
const localTimeoutFactor = 4

// checkConcurrency is how many small checks run at once by default.
const checkConcurrency = 4

type runDefaults struct {
	trials      int
	concurrency int
	budgetUSD   float64
}

func addRunFlags(cmd *cobra.Command, opt *evalsRunOptions, trials int) {
	addSharedRunFlags(cmd, opt, runDefaults{trials: trials, concurrency: 1, budgetUSD: 5})
	flags := cmd.Flags()
	flags.StringVar(&opt.tasks, "tasks", "", "Glob of task JSON files (default: every task)")
	flags.StringSliceVar(&opt.areas, "area", nil, "Run only tasks that test this area of muxon: "+eval.AreaNames()+"; repeat for more")
}

func addSharedRunFlags(cmd *cobra.Command, opt *evalsRunOptions, defaults runDefaults) {
	flags := cmd.Flags()
	flags.Float64Var(&opt.choice.InputPerM, "input-per-m", 0, "Input price in USD per million tokens, for a model that isn't listed")
	flags.Float64Var(&opt.choice.OutputPerM, "output-per-m", 0, "Output price in USD per million tokens, for a model that isn't listed")
	flags.IntVar(&opt.trials, "trials", defaults.trials, "Trials of each")
	flags.IntVar(&opt.concurrency, "concurrency", defaults.concurrency, "Trials to run at once; they share the budget")
	flags.Float64Var(&opt.budgetUSD, "budget-usd", defaults.budgetUSD, "Stop once this many dollars are spent, after the calls that are running; 0 means no limit")
	flags.StringVar(&opt.outDir, "out", defaultOutDir, "Directory for run results")
}

func addModelFlags(cmd *cobra.Command, opt *evalsRunOptions) {
	flags := cmd.Flags()
	flags.StringVar(&opt.choice.Provider, "provider", "", "Provider id; `muxdev evals models` lists them")
	flags.StringVar(&opt.choice.Model, "model", "", "Model id, or the provider's name for it")
}

func addSettingFlags(cmd *cobra.Command, opt *evalsRunOptions) {
	flags := cmd.Flags()
	flags.StringToStringVar(&opt.settings, "set", nil, "Change a model setting: "+eval.OverrideHelp())
	flags.StringSliceVar(&opt.off, "off", nil, "Turn off a part of muxon: "+strings.Join(eval.KnownFeatureNames(), ", "))
}

// armFor returns the model settings of a run. A rerun brings its own.
func armFor(opt evalsRunOptions, modelID string) eval.ModelSpec {
	arm := opt.arm
	arm.ModelID = modelID
	if len(opt.settings) > 0 {
		arm.Overrides = opt.settings
	}
	if len(opt.off) > 0 {
		arm.Features = map[string]bool{}
		for _, name := range opt.off {
			arm.Features[name] = false
		}
	}
	return arm
}

func selectTasks(opt evalsRunOptions) ([]eval.PreparedTask, error) {
	pattern := opt.tasks
	load, fallback := eval.LoadTasks, eval.DefaultTaskGlob
	if opt.small {
		load, fallback = eval.LoadChecks, eval.DefaultCheckGlob
	}
	if pattern == "" {
		pattern = fallback()
	}
	tasks, err := load(pattern)
	if err != nil {
		return nil, err
	}
	tasks, err = eval.FilterTasks(tasks, opt.taskIDs)
	if err != nil {
		return nil, err
	}
	if opt.small {
		return eval.FilterSections(tasks, opt.sections)
	}
	return eval.FilterAreas(tasks, opt.areas)
}

func runEvals(cmd *cobra.Command, opt evalsRunOptions) error {
	if opt.budgetUSD < 0 {
		return fmt.Errorf("--budget-usd must not be negative")
	}
	manifest, localErr, err := loadManifest(cmd.Context())
	if err != nil {
		return err
	}
	local := opt.choice.Provider == router.OllamaProvider
	if local && localErr != nil {
		return localErr
	}
	model, err := eval.SelectModel(manifest, opt.choice)
	if err != nil {
		return err
	}
	providerFor := func(modelID string) (provider.Provider, error) {
		if os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE") != "" {
			return scripted.FromEnv()
		}
		p, _, err := router.NewProviderForRole(manifest, "worker", modelID)
		return p, err
	}
	if _, err := providerFor(model.ID); err != nil {
		return fmt.Errorf("%s: %w", opt.choice.Provider, err)
	}
	tasks, err := selectTasks(opt)
	if err != nil {
		return err
	}
	dataset := ""
	if opt.small {
		dataset = eval.CheckDataset
	}
	progress := eval.NewTrialProgress(cmd.ErrOrStderr())
	progress.Steps = !opt.small
	_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "warning: the model edits and runs code on this machine without a sandbox")
	timeoutFactor := 1
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if local {
		timeoutFactor = localTimeoutFactor
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "loading %s\n", model.ID)
		if err := router.LoadLocalModel(ctx, manifest, model); err != nil {
			return err
		}
	}
	header, rows, err := eval.RunBasket(ctx, tasks, []eval.ModelSpec{armFor(opt, model.ID)}, eval.BasketOptions{
		Trials:        opt.trials,
		Concurrency:   opt.concurrency,
		BudgetUSD:     opt.budgetUSD,
		OutputDir:     opt.outDir,
		MuxonVersion:  "dev",
		Trusted:       true,
		Manifest:      manifest,
		Progress:      progress,
		Dataset:       dataset,
		ProviderFor:   providerFor,
		Rerun:         opt.rerun,
		TimeoutFactor: timeoutFactor,
	})
	if len(rows) > 0 {
		err = errors.Join(err, printReport(cmd, opt.outDir, header, rows))
		recordRun(cmd, opt.outDir, header, rows)
	}
	if err != nil {
		return err
	}
	if header.StoppedReason != "" {
		return fmt.Errorf("run stopped early: %s", header.StoppedReason)
	}
	if broken := eval.CountBroken(rows); broken > 0 {
		return fmt.Errorf("%d of %d trials hit a provider, harness or grader error", broken, len(rows))
	}
	return ctx.Err()
}

func printReport(cmd *cobra.Command, outDir string, header eval.RunHeader, rows []eval.ResultRow) error {
	run := eval.RunRecord{Dir: filepath.Join(outDir, "runs", header.RunID), Header: header, Rows: rows}
	text, err := eval.SaveFailureReport(run)
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprint(out, "\n", text, rerunHint([]eval.RunRecord{run}, []string{header.RunID}, outDir))
	const muxdev = "go run ./harness/cmd/muxdev evals"
	_, _ = fmt.Fprintf(out, "\nSee everything one trial did:\n  %s show %s <task>\n", muxdev, header.RunID)
	if header.Rerun == nil {
		_, _ = fmt.Fprintf(out, "\nMeasure a change to muxon: make it, repeat this run, then compare:\n  %s rerun %s --all\n  %s compare %s\n",
			muxdev, header.RunID, muxdev, header.RunID)
	}
	_, _ = fmt.Fprintf(out, "\nresults %s\n", run.Dir)
	return err
}

// recordRun adds a finished run to the README table. The run itself is already
// saved, so a problem here is a warning. Canned replies say nothing about a model.
func recordRun(cmd *cobra.Command, outDir string, header eval.RunHeader, rows []eval.ResultRow) {
	if os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE") != "" {
		return
	}
	board, err := eval.OpenScoreboard()
	if err == nil {
		err = board.Record([]eval.RunRecord{{Header: header, Rows: rows}})
	}
	if err != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "warning: this run is not in the README table: %v\nadd it from the repo root: go run ./harness/cmd/muxdev evals table %s\n",
			err, quoteArg(filepath.Join(outDir, "runs", header.RunID)))
		return
	}
	_, _ = fmt.Fprintf(cmd.OutOrStdout(), "updated %s and %s; commit both to keep this result\n", board.Readme, board.Log)
}

func newEvalsModelsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "models",
		Short: "List the providers and models evals can use",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			manifest, localErr, err := loadManifest(cmd.Context())
			if err != nil {
				return err
			}
			table := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
			_, _ = fmt.Fprintln(table, "PROVIDER\tMODEL\tINPUT $/M\tOUTPUT $/M\tKEY")
			providers, err := menuProviders(manifest)
			if err != nil {
				return err
			}
			for _, p := range providers {
				key := "found"
				if !p.KeyFound {
					key = "set " + p.KeyEnv
				}
				if p.KeyEnv == "" {
					key = "not needed"
				}
				for _, model := range p.Models {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%.2f\t%.2f\t%s\n", p.Name, model.ID, model.InputPerM, model.OutputPerM, key)
				}
			}
			if err := table.Flush(); err != nil {
				return err
			}
			if localErr != nil {
				_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "\nno local models: %v\n", localErr)
			}
			return nil
		},
	}
}
