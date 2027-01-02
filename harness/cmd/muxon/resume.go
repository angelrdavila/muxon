package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"time"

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
		noProject, err := withoutProject(cmd, nil)
		if err != nil {
			return err
		}
		if noProject {
			if dir, err = app.NoProjectFolder(); err != nil {
				return err
			}
		} else if err := app.CheckProject(dir); err != nil {
			return exitError{code: 3, msg: err.Error() + ". Use --no-project for such a chat"}
		}
		if list, _ := cmd.Flags().GetBool("list"); list {
			return listSessions(cmd.Context(), cmd.OutOrStdout(), dir, flagJSON)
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
		eff, _ := app.SessionOptions{Workspace: dir, NoProject: saved.NoProject}.Settings()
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
			NoProject:     saved.NoProject,
		})
	},
}

func init() {
	resumeCmd.Flags().Bool("list", false, "List the saved sessions instead, the last used one first")
	noProjectFlag(resumeCmd, "Resume a chat without a project")
	refuseIncognito(resumeCmd, "nothing of an incognito chat is kept, so there is none to resume. Start one with muxon --incognito")
	rootCmd.AddCommand(resumeCmd)
}

// savedLine is a saved session for scripts.
type savedLine struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Active   time.Time `json:"last_active"`
	Worktree string    `json:"worktree,omitempty"`
}

// listSessions writes the sessions that muxon resume can go on with.
func listSessions(ctx context.Context, out io.Writer, dir string, asJSON bool) error {
	list, err := app.Sessions(ctx, app.SessionFilter{Workspace: dir})
	if err != nil {
		return err
	}
	lines := json.NewEncoder(out)
	for _, s := range list.Sessions {
		if s.Deleted {
			continue
		}
		if asJSON {
			if err := lines.Encode(savedLine{ID: s.ID, Title: s.Title, Active: s.Active, Worktree: s.Folder}); err != nil {
				return err
			}
			continue
		}
		title := s.Title
		if title == "" {
			title = "(no goal)"
		}
		if _, err := fmt.Fprintf(out, "%s  %s · %s\n", s.ID, title, app.Ago(s.Active, time.Now())); err != nil {
			return err
		}
	}
	if !asJSON && len(list.Sessions) == 0 {
		_, err = fmt.Fprintln(out, "No sessions are saved here.")
	}
	return err
}
