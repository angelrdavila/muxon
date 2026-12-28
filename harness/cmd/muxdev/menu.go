package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/eval"
	"github.com/PLACEHOLDER/muxon/harness/internal/ui/devmenu"
)

func runMenu(cmd *cobra.Command, skipCommands bool) error {
	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		return errors.New("the menu needs a terminal; use flags instead, see: muxdev evals run --help")
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return err
	}
	providers, err := menuProviders(manifest)
	if err != nil {
		return err
	}
	tasks, err := eval.LoadTasks(eval.DefaultTaskGlob())
	if err != nil {
		return err
	}
	sel, ok, err := devmenu.Run(cmd.Context(), devmenu.Options{
		Providers: providers, Tasks: tasks, SkipCommands: skipCommands,
	})
	if err != nil || !ok {
		return err
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "to repeat this run: %s\n", repeatCommand(sel))
	return runEvals(cmd, evalsRunOptions{
		choice:      eval.ModelChoice{Provider: sel.Provider, Model: sel.Model},
		taskIDs:     sel.TaskIDs,
		trials:      sel.Trials,
		concurrency: 1,
		budgetUSD:   sel.BudgetUSD,
		outDir:      filepath.Join(".muxon", "eval"),
	})
}

func menuProviders(manifest *config.Manifest) ([]devmenu.Provider, error) {
	scripted := os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE") != ""
	var providers []devmenu.Provider
	for _, name := range eval.ProviderNames() {
		models, err := eval.PricedModels(manifest, name)
		if err != nil {
			return nil, err
		}
		if len(models) == 0 {
			continue
		}
		id := models[0].Provider
		env := manifest.Providers[id].APIKeyEnv
		_, keyErr := config.ResolveProviderKey(env, id)
		providers = append(providers, devmenu.Provider{
			Name: name, KeyEnv: env, KeyFound: scripted || keyErr == nil, Models: models,
		})
	}
	return providers, nil
}

func repeatCommand(sel devmenu.Selection) string {
	args := []string{
		"muxdev evals run",
		"--provider", sel.Provider,
		"--model", sel.Model,
		"--trials", strconv.Itoa(sel.Trials),
		"--budget-usd", strconv.FormatFloat(sel.BudgetUSD, 'f', -1, 64),
	}
	for _, id := range sel.TaskIDs {
		args = append(args, "--task", id)
	}
	return strings.Join(args, " ")
}
