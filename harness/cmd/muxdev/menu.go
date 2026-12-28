package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strconv"
	"strings"

	"github.com/mattn/go-isatty"
	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/eval"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
	"github.com/PLACEHOLDER/muxon/harness/internal/ui/devmenu"
)

func runMenu(cmd *cobra.Command) error {
	if !isatty.IsTerminal(os.Stdin.Fd()) || !isatty.IsTerminal(os.Stdout.Fd()) {
		return errors.New("the menu needs a terminal; use flags instead, see: muxdev evals run --help")
	}
	manifest, localErr, err := loadManifest(cmd.Context())
	if err != nil {
		return err
	}
	if localErr != nil {
		_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "no local models: %v\n", localErr)
	}
	providers, err := menuProviders(manifest)
	if err != nil {
		return err
	}
	tasks, err := eval.LoadTasks(eval.DefaultTaskGlob())
	if err != nil {
		return err
	}
	checks, err := eval.LoadChecks(eval.DefaultCheckGlob())
	if err != nil {
		return err
	}
	sel, ok, err := devmenu.Run(cmd.Context(), devmenu.Options{Providers: providers, Checks: checks, Tasks: tasks})
	if err != nil || !ok {
		return err
	}
	_, _ = fmt.Fprintf(cmd.ErrOrStderr(), "to repeat this run: %s\n", repeatCommand(sel))
	concurrency := 1
	if sel.Checks && sel.Provider != router.OllamaProvider {
		concurrency = checkConcurrency
	}
	return runEvals(cmd, evalsRunOptions{
		small:       sel.Checks,
		choice:      eval.ModelChoice{Provider: sel.Provider, Model: sel.Model},
		taskIDs:     sel.TaskIDs,
		trials:      sel.Trials,
		concurrency: concurrency,
		budgetUSD:   sel.BudgetUSD,
		outDir:      defaultOutDir,
	})
}

// loadManifest returns the models of muxon and of a running Ollama. The first
// error says why there are no local models, which matters only if one is wanted.
func loadManifest(ctx context.Context) (manifest *config.Manifest, localErr, err error) {
	manifest, err = config.LoadMergedManifest()
	if err != nil {
		return nil, nil, err
	}
	return manifest, router.AddLocalModels(ctx, manifest), nil
}

func menuProviders(manifest *config.Manifest) ([]devmenu.Provider, error) {
	scripted := os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE") != ""
	var providers []devmenu.Provider
	for _, name := range eval.ProviderNames() {
		if _, ok := manifest.Providers[name]; name == router.OllamaProvider && !ok {
			continue
		}
		models, err := eval.PricedModels(manifest, name)
		if err != nil {
			return nil, err
		}
		if len(models) == 0 {
			continue
		}
		id := models[0].Provider
		env := manifest.Providers[id].APIKeyEnv
		keyErr := error(nil)
		if env != "" {
			_, keyErr = config.ResolveProviderKey(env, id)
		}
		providers = append(providers, devmenu.Provider{
			Name: name, KeyEnv: env, KeyFound: scripted || keyErr == nil, Models: models,
		})
	}
	return providers, nil
}

func repeatCommand(sel devmenu.Selection) string {
	command, flag := "muxdev evals run", "--task"
	if sel.Checks {
		command, flag = "muxdev evals check", "--check"
	}
	args := []string{
		command,
		"--provider", sel.Provider,
		"--model", sel.Model,
		"--trials", strconv.Itoa(sel.Trials),
		"--budget-usd", strconv.FormatFloat(sel.BudgetUSD, 'f', -1, 64),
	}
	for _, id := range sel.TaskIDs {
		args = append(args, flag, id)
	}
	return strings.Join(args, " ")
}
