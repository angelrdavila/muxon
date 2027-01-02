package main

import (
	"errors"
	"fmt"
	"slices"
	"strings"
	"text/tabwriter"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/router"
)

var modelsCmd = &cobra.Command{
	Use:   "models",
	Short: "List and inspect models",
}

var modelsListCmd = &cobra.Command{
	Use:   "list [words]",
	Short: "List the models that muxon uses, or all models and their prices",
	Long: `List the models that muxon uses for its roles.

With --all or words to search for, list the models of all providers and what they cost. muxon
asks the providers for their models, which costs nothing. --sort lists all of them by name, or by
cost with the lowest price for input tokens first. Models that need a key come last.`,
	Example: `  muxon models list --all
  muxon models list sonnet
  muxon models list --sort cost`,
	RunE: func(cmd *cobra.Command, args []string) error {
		sorting, _ := cmd.Flags().GetString("sort")
		order, err := app.ParseModelOrder(sorting)
		if err != nil {
			return fmt.Errorf("--sort: %w", err)
		}
		if all, _ := cmd.Flags().GetBool("all"); all || len(args) > 0 || order.Sorts() {
			return listAllModels(cmd, strings.Join(args, " "), order)
		}
		m, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		for _, role := range []string{"worker", "router", "escalated"} {
			md, err := m.ResolveRole(role)
			if err != nil {
				continue
			}
			fmt.Fprintf(cmd.OutOrStdout(), "%s %s %s %s\n", role, md.ID, md.Provider, md.Capabilities.ToolProtocol)
		}
		return nil
	},
}

// listAllModels prints the models of all providers that contain every word of query.
func listAllModels(cmd *cobra.Command, query string, order app.ModelOrder) error {
	options, err := app.OtherModels(cmd.Context(), app.Connection{}, true)
	if err != nil {
		fmt.Fprintln(cmd.ErrOrStderr(), "warning: "+strings.ReplaceAll(err.Error(), "\n", "\nwarning: "))
	}
	options = slices.DeleteFunc(app.FilterOptions(options, query, order), func(o app.ModelOption) bool { return o.Name == "" })
	if len(options) == 0 {
		return errors.New("no model matches")
	}
	out := tabwriter.NewWriter(cmd.OutOrStdout(), 0, 0, 2, ' ', 0)
	for _, option := range options {
		fmt.Fprintf(out, "%s\t%s\n", option.Ref(), option.Note())
	}
	return out.Flush()
}

var modelsShowCmd = &cobra.Command{
	Use:   "show <id or provider/model>",
	Short: "Show one model",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		m, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		if err := app.KnowModel(cmd.Context(), m, args[0]); err != nil {
			return err
		}
		md, err := m.ResolveModel(args[0])
		if err != nil {
			return err
		}
		rates := "unset"
		if md.Free {
			rates = "free"
		}
		if md.InputPerM != 0 || md.OutputPerM != 0 {
			rates = fmt.Sprintf("in=%.4f out=%.4f", md.InputPerM, md.OutputPerM)
		}
		protocol := md.Capabilities.ToolProtocol
		if md.Capabilities.ProtocolAssumed {
			protocol += " (native if the model turns out to call tools)"
		}
		fmt.Printf("%s provider=%s model=%s protocol=%s rates=%s\n", md.ID, md.Provider, md.Model, protocol, rates)
		return nil
	},
}

var modelsProbeCmd = &cobra.Command{
	Use:   "probe <id or provider/model>",
	Short: "Probe a model endpoint and write a catalog snippet",
	Args:  cobra.ExactArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		m, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		if err := app.KnowModel(cmd.Context(), m, args[0]); err != nil {
			return err
		}
		md, err := m.ResolveModel(args[0])
		if err != nil {
			return err
		}
		pd, err := m.ProviderForModel(md)
		if err != nil {
			return err
		}
		key, _ := config.ResolveProviderKey(pd.APIKeyEnv, md.Provider)
		if active, _ := config.SignedIn(md.Provider); active && key == "" {
			return fmt.Errorf("a probe needs an API key, because it does not use your sign-in to %s; set %s", md.Provider, pd.APIKeyEnv)
		}
		sn, err := router.Probe(cmd.Context(), *md, pd, key)
		if err != nil {
			return err
		}
		if err := router.WriteSnippet(sn); err != nil {
			return err
		}
		fmt.Printf("probe %s structured_output=%s tool_protocol=%s\n%s\n", sn.ModelID, sn.StructuredOutput, sn.ToolProtocol, sn.Note)
		return nil
	},
}

func init() {
	modelsListCmd.Flags().Bool("all", false, "List the models of all providers with their prices")
	modelsListCmd.Flags().String("sort", string(app.UsualOrder), "Order of all models: usual, name or cost")
	modelsCmd.AddCommand(modelsListCmd, modelsShowCmd, modelsProbeCmd)
	rootCmd.AddCommand(modelsCmd)
}
