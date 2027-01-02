package main

import (
	"log/slog"
	"os"

	"github.com/spf13/cobra"
)

var (
	flagJSON      bool
	flagQuiet     bool
	flagVerbose   bool
	flagDirectory string
)

func bindGlobalFlags(cmd *cobra.Command) {
	cmd.PersistentFlags().BoolVar(&flagJSON, "json", false, "Machine-readable NDJSON on stdout")
	cmd.PersistentFlags().BoolVarP(&flagQuiet, "quiet", "q", false, "Errors and final outcome only")
	cmd.PersistentFlags().BoolVarP(&flagVerbose, "verbose", "v", false, "Extra harness logging to stderr")
	cmd.PersistentFlags().StringVarP(&flagDirectory, "directory", "C", "", "Workspace root")
}

func setupLogging() {
	if flagVerbose {
		slog.SetDefault(slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))
	}
}

// noProjectFlag adds --no-project to a command.
func noProjectFlag(cmd *cobra.Command, usage string) {
	cmd.Flags().Bool("no-project", false, usage)
}

// withoutProject reports whether the user asked for a chat without a project, which goes with
// nothing that names or needs one.
func withoutProject(cmd *cobra.Command, args []string) (bool, error) {
	if on, _ := cmd.Flags().GetBool("no-project"); !on {
		return false, nil
	}
	if len(args) > 0 {
		return false, exitError{code: 3, msg: "--no-project does not go with a path"}
	}
	for _, name := range []string{"directory", "worktree", "uncommitted", "eval"} {
		flag := cmd.Flags().Lookup(name)
		if flag != nil && flag.Changed && flag.Value.String() != "false" {
			return false, exitError{code: 3, msg: "--no-project does not go with --" + name}
		}
	}
	return true, nil
}

func workspaceDir(cmd *cobra.Command) (string, error) {
	if flagDirectory != "" {
		return absPath(flagDirectory)
	}
	if d, _ := cmd.Flags().GetString("directory"); d != "" {
		return absPath(d)
	}
	wd, err := os.Getwd()
	if err != nil {
		return "", err
	}
	return wd, nil
}
