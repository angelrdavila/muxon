package main

import (
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/PLACEHOLDER/muxon/harness/internal/app"
	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/ui/tui"
)

var chatCmd = &cobra.Command{
	Use:   "chat [path]",
	Short: "Interactive session",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		return startChat(cmd, args)
	},
}

func init() {
	rootCmd.RunE = func(cmd *cobra.Command, args []string) error {
		return startChat(cmd, args)
	}
	rootCmd.AddCommand(chatCmd)
}

func startChat(cmd *cobra.Command, args []string) error {
	setupLogging()
	dir, err := workspaceDir(cmd)
	if err != nil {
		return err
	}
	if len(args) == 1 {
		dir, err = absPath(args[0])
		if err != nil {
			return err
		}
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return err
	}
	start, err := startConnection(manifest)
	if err != nil {
		return exitError{code: 3, msg: err.Error()}
	}
	eff, _ := config.LoadEffective(dir)
	trusted := security.WorkspaceTrusted(dir, false)
	ctx, stop := app.UntilQuit(cmd.Context())
	defer stop()
	if err := tui.Run(ctx, tui.Options{
		Workspace:     dir,
		Trusted:       trusted,
		Connection:    start.Connection,
		Version:       version,
		Permission:    eff.Permission,
		MaxPermission: eff.MaxPermission,
		SetupHint:     start.Hint,
		AutoConnect:   start.Reconnect,
	}); err != nil {
		return fmt.Errorf("chat: %w", err)
	}
	return nil
}

// startConnection is [app.StartConnection], or the scripted provider in tests.
func startConnection(manifest *config.Manifest) (app.Start, error) {
	if os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE") == "" {
		return app.StartConnection(manifest)
	}
	p, _, err := loadRunProvider(manifest, "")
	if err != nil {
		return app.Start{}, err
	}
	conn := app.Connection{Provider: p, Manifest: manifest}
	if worker, err := manifest.ResolveRole("worker"); err == nil {
		conn.Model = worker.Model
	}
	return app.Start{Connection: conn}, nil
}
