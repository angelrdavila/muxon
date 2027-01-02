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
