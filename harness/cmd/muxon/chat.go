package main

import (
	"context"
	"errors"
	"fmt"
	"os"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/ui/tui"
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
	for _, cmd := range []*cobra.Command{rootCmd, chatCmd} {
		cmd.Flags().Bool("worktree", false, "Work in a new git worktree on its own branch, beside other sessions (default: [worktree] always in ~/.muxon/config.toml)")
		cmd.Flags().Bool("uncommitted", false, "With --worktree: take the uncommitted changes along")
		noProjectFlag(cmd, "Chat without a project, in an empty folder of its own in ~/.muxon/chats")
		incognitoFlag(cmd)
	}
}

func startChat(cmd *cobra.Command, args []string) error {
	setupLogging()
	noProject, err := withoutProject(cmd, args)
	if err != nil {
		return err
	}
	incognito, err := alone(cmd, args, "incognito")
	if err != nil {
		return err
	}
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
	ctx, stop := app.UntilQuit(cmd.Context())
	defer stop()
	var at app.SessionOptions
	switch {
	case incognito:
		at, err = incognitoPlace()
	case noProject:
		at, err = chatPlace(ctx)
	default:
		at, err = sessionPlace(ctx, cmd, dir)
	}
	if err != nil {
		return err
	}
	eff, _ := at.Settings()
	if err := tui.Run(ctx, tui.Options{
		Workspace:     at.Workspace,
		SessionID:     at.ID,
		Trusted:       security.WorkspaceTrusted(at.Workspace, at.Trusted),
		Connection:    start.Connection,
		Version:       version,
		Permission:    eff.Permission,
		MaxPermission: eff.MaxPermission,
		SetupHint:     start.Hint,
		AutoConnect:   start.Reconnect,
		Worktree:      at.Worktree,
		NoProject:     at.NoProject,
		Claim:         at.Claim,
	}); err != nil {
		return fmt.Errorf("chat: %w", err)
	}
	return nil
}

// chatPlace makes the folder of a new chat without a project.
func chatPlace(ctx context.Context) (app.SessionOptions, error) {
	made, err := app.NewChatFolder(ctx)
	if err != nil {
		return app.SessionOptions{}, err
	}
	return made.SessionOptions(), nil
}

// incognitoPlace makes the folder of a new incognito chat.
func incognitoPlace() (app.SessionOptions, error) {
	made, err := app.NewIncognitoFolder()
	if err != nil {
		return app.SessionOptions{}, err
	}
	return made.SessionOptions(), nil
}

// sessionPlace says where a new session works: in dir, or in a new worktree of it if the user
// asked for one, now or in the settings.
func sessionPlace(ctx context.Context, cmd *cobra.Command, dir string) (app.SessionOptions, error) {
	if err := app.CheckProject(dir); err != nil {
		return app.SessionOptions{}, exitError{code: 3, msg: err.Error() + ". Use --no-project for such a chat"}
	}
	wanted, _ := cmd.Flags().GetBool("worktree")
	uncommitted, _ := cmd.Flags().GetBool("uncommitted")
	if !cmd.Flags().Changed("worktree") {
		always, err := app.StartsInWorktree(ctx, dir)
		if err != nil {
			fmt.Fprintln(cmd.ErrOrStderr(), "muxon: "+err.Error())
		}
		wanted = always
	}
	switch {
	case uncommitted && !wanted:
		return app.SessionOptions{}, exitError{code: 3, msg: "--uncommitted needs --worktree"}
	case !wanted:
		at, err := app.WorktreeOf(ctx, dir)
		return app.SessionOptions{Workspace: dir, Worktree: at}, err
	}
	fmt.Fprintln(cmd.ErrOrStderr(), "Making a worktree of "+dir)
	made, err := app.NewWorktree(ctx, app.WorktreeOptions{Project: dir, Uncommitted: uncommitted})
	const inFolder = "start muxon with --worktree=false to work in the folder itself"
	if errors.Is(err, app.ErrUntrusted) {
		return app.SessionOptions{}, exitError{code: 3, msg: err.Error() + ". Run muxon trust add, or " + inFolder}
	}
	if err != nil {
		return app.SessionOptions{}, exitError{code: 3, msg: err.Error() + ". Or " + inFolder}
	}
	return made.SessionOptions(false), nil
}

// startConnection is [app.StartConnection], or the scripted provider in tests.
func startConnection(manifest *config.Manifest) (app.Start, error) {
	if os.Getenv("MUXON_SCRIPTED_PROVIDER_FILE") == "" {
		return app.StartConnection(manifest)
	}
	p, _, err := loadRunProvider(context.Background(), manifest, "")
	if err != nil {
		return app.Start{}, err
	}
	conn := app.Connection{Provider: p, Manifest: manifest}
	if worker, err := manifest.ResolveRole("worker"); err == nil {
		conn.Model = worker.Model
	}
	return app.Start{Connection: conn}, nil
}
