package main

import (
	"errors"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/ui/tui"
)

var resumeCmd = &cobra.Command{
	Use:   "resume [session-id]",
	Short: "Resume an interactive session",
	Args:  cobra.MaximumNArgs(1),
	RunE: func(cmd *cobra.Command, args []string) error {
		dir, err := workspaceDir(cmd)
		if err != nil {
			return err
		}
		id := ""
		if len(args) == 1 {
			id = args[0]
		}
		saved, err := app.FindSession(cmd.Context(), dir, id)
		if err != nil {
			return err
		}
		dir = saved.Workspace
		id, past, err := app.LoadPast(dir, saved.ID)
		var newer *app.NewerSessionError
		if errors.As(err, &newer) {
			return exitError{code: 3, msg: err.Error()}
		}
		if err != nil {
			return err
		}
		claim, err := app.ClaimSession(dir, id)
		if err != nil {
			return exitError{code: 3, msg: err.Error()}
		}
		defer claim.Release()
		manifest, err := config.LoadMergedManifest()
		if err != nil {
			return err
		}
		start, err := startConnection(manifest)
		if err != nil {
			return exitError{code: 3, msg: err.Error()}
		}
		eff, _ := config.LoadEffective(dir)
		ctx, stop := app.UntilQuit(cmd.Context())
		defer stop()
		return tui.Run(ctx, tui.Options{
			Workspace:     dir,
			SessionID:     id,
			Trusted:       security.WorkspaceTrusted(dir, false),
			Connection:    start.Connection,
			Version:       version,
			Permission:    eff.Permission,
			MaxPermission: eff.MaxPermission,
			SetupHint:     start.Hint,
			AutoConnect:   start.Reconnect,
			Resumed:       &past,
			Claim:         claim,
			Worktree:      saved.Worktree,
		})
	},
}

func init() {
	rootCmd.AddCommand(resumeCmd)
}
