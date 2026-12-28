// Command muxdev runs muxon's development tasks. It is not part of a release.
package main

import (
	"os"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

func main() {
	if err := newRootCmd().Execute(); err != nil {
		os.Exit(1)
	}
}

func newRootCmd() *cobra.Command {
	root := &cobra.Command{
		Use:   "muxdev",
		Short: "Development tasks for the muxon project",
		Long: `Development tasks for the muxon project.

Run it with no arguments for an interactive menu.`,
		Args:         cobra.NoArgs,
		SilenceUsage: true,
		PersistentPreRunE: func(*cobra.Command, []string) error {
			wd, err := os.Getwd()
			if err != nil {
				return err
			}
			_, err = config.LoadDotEnv(wd)
			return err
		},
		RunE: func(cmd *cobra.Command, _ []string) error {
			return runMenu(cmd, false)
		},
	}
	root.AddCommand(newEvalsCmd())
	return root
}
