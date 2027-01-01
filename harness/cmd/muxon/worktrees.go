package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

var worktreesCmd = &cobra.Command{
	Use:   "worktrees",
	Short: "List the git worktrees of the project, with uncommitted work and size",
	Args:  cobra.NoArgs,
	RunE: func(cmd *cobra.Command, args []string) error {
		setupLogging()
		dir, err := workspaceDir(cmd)
		if err != nil {
			return err
		}
		return listWorktrees(cmd.Context(), cmd.OutOrStdout(), dir, flagJSON)
	},
}

func init() {
	rootCmd.AddCommand(worktreesCmd)
}

func listWorktrees(ctx context.Context, out io.Writer, dir string, asJSON bool) error {
	list, err := app.Worktrees(ctx, dir, false)
	if err != nil {
		msg := app.DescribeWorktreesError(err)
		if errors.Is(err, app.ErrUntrusted) {
			msg += " Run muxon trust add " + dir
		}
		return exitError{code: 3, msg: msg}
	}
	list.Inspect(ctx, func(i int, w app.ProjectWorktree) { list.Worktrees[i] = w })
	if err := ctx.Err(); err != nil {
		return err
	}
	here := list.At(dir)
	if asJSON {
		return writeWorktreesJSON(out, list, here)
	}
	for i, w := range list.Worktrees {
		mark := " "
		if i == here {
			mark = "*"
		}
		name := w.Name()
		if w.Main {
			name += " (the repository's own folder)"
		}
		lines := []string{list.DescribeState(w), w.DescribeUsage(time.Now()), w.DescribeSessions(), w.Root}
		if len(w.Sessions) > 0 && !w.Gone {
			lines[2] += " · " + resumeCommand(dir, w.Sessions[0])
		}
		fmt.Fprintf(out, "%s %s\n", mark, name)
		for _, line := range lines {
			if line != "" {
				fmt.Fprintf(out, "    %s\n", strings.ReplaceAll(line, "\n", " "))
			}
		}
		fmt.Fprintln(out)
	}
	fmt.Fprintln(out, list.Describe())
	fmt.Fprintln(out, list.DescribeBase())
	return nil
}

// resumeCommand is how to go on with a session from dir.
func resumeCommand(dir string, s app.SessionInfo) string {
	if s.Project == dir {
		return "muxon resume " + s.ID
	}
	return fmt.Sprintf("muxon resume -C \"%s\" %s", s.Project, s.ID)
}

// worktreeLine is a worktree for scripts. What muxon could not find out is null, and Problems
// says why.
type worktreeLine struct {
	Path     string `json:"path"`
	Branch   string `json:"branch,omitempty"`
	Commit   string `json:"commit,omitempty"`
	Main     bool   `json:"main"`
	Current  bool   `json:"current"`
	Locked   bool   `json:"locked"`
	Missing  bool   `json:"missing"`
	Base     string `json:"base,omitempty"`
	Changed  *int   `json:"uncommitted_files"`
	Unmerged *int   `json:"unmerged_commits"`
	Bytes    *int64 `json:"size_bytes"`
	// LastChange is when a file was last written.
	LastChange *time.Time        `json:"last_change"`
	Sessions   []worktreeSession `json:"sessions"`
	Problems   []string          `json:"problems,omitempty"`
}

type worktreeSession struct {
	ID       string    `json:"id"`
	Title    string    `json:"title"`
	Active   time.Time `json:"last_active"`
	Archived bool      `json:"archived"`
}

func writeWorktreesJSON(out io.Writer, list app.WorktreeList, here int) error {
	lines := json.NewEncoder(out)
	for i, w := range list.Worktrees {
		line := worktreeLine{
			Path: w.Root, Branch: w.Branch, Commit: w.Commit, Main: w.Main, Current: i == here, Locked: w.Locked, Missing: w.Gone,
			Base: list.Base.Name, Sessions: []worktreeSession{},
		}
		for _, s := range w.Sessions {
			line.Sessions = append(line.Sessions, worktreeSession{ID: s.ID, Title: s.Title, Active: s.Active, Archived: s.Archived})
		}
		for _, err := range []error{w.StateErr, w.UsageErr} {
			if err != nil {
				line.Problems = append(line.Problems, err.Error())
			}
		}
		if w.State != nil {
			line.Changed = &w.State.Uncommitted
			if list.Base.Name != "" {
				line.Unmerged = &w.State.Unmerged
			}
			if w.State.Incomplete != "" {
				line.Problems = append(line.Problems, "there may be more uncommitted files: "+w.State.Incomplete)
			}
		}
		if w.Usage != nil {
			line.Bytes = &w.Usage.Bytes
			if !w.Usage.Changed.IsZero() {
				line.LastChange = &w.Usage.Changed
			}
			if w.Usage.Partial {
				line.Problems = append(line.Problems, "some files could not be read, so the size may be larger")
			}
		}
		if err := lines.Encode(line); err != nil {
			return err
		}
	}
	return nil
}
