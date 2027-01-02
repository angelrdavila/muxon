package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

var rootCmd = &cobra.Command{
	Use:          "muxon",
	Short:        "muxon coding agent harness",
	SilenceUsage: true,
	PersistentPreRunE: func(cmd *cobra.Command, args []string) error {
		app.SweepIncognito()
		for _, name := range []string{"no-project", "incognito"} {
			if on, _ := cmd.Flags().GetBool(name); on {
				return nil
			}
		}
		wd, err := os.Getwd()
		if err != nil {
			return err
		}
		return app.LoadDotEnv(cmd.Context(), wd)
	},
}

func execute() error {
	defer app.StopServers()
	return rootCmd.Execute()
}

func init() {
	bindGlobalFlags(rootCmd)
	rootCmd.AddCommand(versionCmd)
	rootCmd.AddCommand(runCmd)
}

func exitErr(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}
