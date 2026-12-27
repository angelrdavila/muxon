package main

import (
	"fmt"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/eval"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/scripted"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
)

type evalsRunOptions struct {
	choice      eval.ModelChoice
	tasks       string
	taskIDs     []string
	trials      int
	concurrency int
	budgetUSD   float64
	outDir      string
}

func newEvalsCmd() *cobra.Command {
	cmd := &cobra.Command{
		Use:   "evals",
		Short: "Run the eval tasks against a real model; opens a menu without a subcommand",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMenu(cmd, true)
		},
	}
	cmd.AddCommand(newEvalsRunCmd(), newEvalsModelsCmd())
	return cmd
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
  muxdev evals run --provider deepinfra --model qwen3-32b --trials 3
  muxdev evals run --provider opencode --model opencode-go-kimi --tasks 'evals/tasks/muxon-*.json'`,
		Args: cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runEvals(cmd, opt)
		},
	}
	flags := cmd.Flags()
	flags.StringVar(&opt.choice.Provider, "provider", "", "Provider: "+strings.Join(eval.ProviderNames(), ", "))
	flags.StringVar(&opt.choice.Model, "model", "", "Model id, or the provider's name for it")
	flags.Float64Var(&opt.choice.InputPerM, "input-per-m", 0, "Input price in USD per million tokens, for a model that isn't listed")
	flags.Float64Var(&opt.choice.OutputPerM, "output-per-m", 0, "Output price in USD per million tokens, for a model that isn't listed")
	flags.StringVar(&opt.tasks, "tasks", "", "Glob of task JSON files (default: every task)")
	flags.StringSliceVar(&opt.taskIDs, "task", nil, "Run only the task with this id; repeat for more")
	flags.IntVar(&opt.trials, "trials", 1, "Trials per task")
	flags.IntVar(&opt.concurrency, "concurrency", 1, "Trials to run at once; has no effect with a budget")
	flags.Float64Var(&opt.budgetUSD, "budget-usd", 5, "Stop once this many dollars are spent; 0 means no limit")
	flags.StringVar(&opt.outDir, "out", filepath.Join(".muxon", "eval"), "Directory for run results")
	_ = cmd.MarkFlagRequired("provider")
	return cmd
}

func runEvals(cmd *cobra.Command, opt evalsRunOptions) error {
	if opt.budgetUSD < 0 {
		return fmt.Errorf("--budget-usd must not be negative")
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return err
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
	pattern := opt.tasks
	if pattern == "" {
		pattern = eval.DefaultTaskGlob()
	}
	tasks, err := eval.LoadTasks(pattern)
	if err != nil {
		return err
	}
	tasks, err = eval.FilterTasks(tasks, opt.taskIDs)
	if err != nil {
		return err
	}
	_, _ = fmt.Fprintln(cmd.ErrOrStderr(), "warning: the model edits and runs code on this machine without a sandbox")
	ctx, stop := signal.NotifyContext(cmd.Context(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	header, rows, err := eval.RunBasket(ctx, tasks, []eval.ModelSpec{{ModelID: model.ID}}, eval.BasketOptions{
		Trials:       opt.trials,
		Concurrency:  opt.concurrency,
		BudgetUSD:    opt.budgetUSD,
		OutputDir:    opt.outDir,
		MuxonVersion: "dev",
		Trusted:      true,
		Manifest:     manifest,
		Progress:     eval.NewTrialProgress(cmd.ErrOrStderr()),
		ProviderFor:  providerFor,
	})
	if err != nil {
		return err
	}
	out := cmd.OutOrStdout()
	_, _ = fmt.Fprint(out, eval.FormatGroupedReport(rows))
	_, _ = fmt.Fprintf(out, "results %s\n", filepath.Join(opt.outDir, "runs", header.RunID))
	if header.StoppedReason != "" {
		return fmt.Errorf("run stopped early: %s", header.StoppedReason)
	}
	if broken := eval.CountBroken(rows); broken > 0 {
		return fmt.Errorf("%d of %d trials hit a provider, harness or grader error", broken, len(rows))
	}
	return ctx.Err()
}

func newEvalsModelsCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "models",
		Short: "List the providers and models evals can use",
		Args:  cobra.NoArgs,
		RunE: func(cmd *cobra.Command, _ []string) error {
			manifest, err := config.LoadMergedManifest()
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
				for _, model := range p.Models {
					_, _ = fmt.Fprintf(table, "%s\t%s\t%.2f\t%.2f\t%s\n", p.Name, model.ID, model.InputPerM, model.OutputPerM, key)
				}
			}
			return table.Flush()
		},
	}
}
