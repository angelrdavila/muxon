package main

import (
	"log"
	"log/slog"
	"os"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/mask"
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

// setupLogging sends the log to stderr, without the values of the user's secrets.
func setupLogging() {
	stderr := mask.Log{To: os.Stderr}
	log.SetOutput(stderr)
	if flagVerbose {
		slog.SetDefault(slog.New(slog.NewTextHandler(stderr, &slog.HandlerOptions{Level: slog.LevelDebug})))
	}
}

// noProjectFlag adds --no-project to a command.
func noProjectFlag(cmd *cobra.Command, usage string) {
	cmd.Flags().Bool("no-project", false, usage)
}

// withoutProject reports whether the user asked for a chat without a project, which goes with
// nothing that names or needs one.
func withoutProject(cmd *cobra.Command, args []string) (bool, error) {
	return alone(cmd, args, "no-project")
}

// incognitoFlag adds --incognito to a command.
func incognitoFlag(cmd *cobra.Command) {
	cmd.Flags().Bool("incognito", false, "Chat without a project and keep nothing of it: the conversation and its files are deleted at the end")
}

// refuseIncognito adds --incognito to a command that can't have it. It is there to say why.
func refuseIncognito(cmd *cobra.Command, why string) {
	incognitoFlag(cmd)
	cobra.CheckErr(cmd.Flags().MarkHidden("incognito"))
	cmd.PreRunE = func(cmd *cobra.Command, _ []string) error {
		if on, _ := cmd.Flags().GetBool("incognito"); on {
			return exitError{code: 3, msg: why}
		}
		return nil
	}
}

// alone reports whether the user set the flag name, which goes with nothing that names or needs
// a project.
func alone(cmd *cobra.Command, args []string, name string) (bool, error) {
	if on, _ := cmd.Flags().GetBool(name); !on {
		return false, nil
	}
	if len(args) > 0 {
		return false, exitError{code: 3, msg: "--" + name + " does not go with a path"}
	}
	for _, other := range []string{"directory", "worktree", "uncommitted", "eval"} {
		flag := cmd.Flags().Lookup(other)
		if flag != nil && flag.Changed && flag.Value.String() != "false" {
			return false, exitError{code: 3, msg: "--" + name + " does not go with --" + other}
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
