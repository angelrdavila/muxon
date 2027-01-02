package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"slices"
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

var worktreesDeleteCmd = &cobra.Command{
	Use:   "delete [branch or folder]...",
	Short: "Delete worktrees with their files. Branches stay",
	RunE: func(cmd *cobra.Command, args []string) error {
		setupLogging()
		dir, err := workspaceDir(cmd)
		if err != nil {
			return err
		}
		var which deletion
		which.names = args
		which.merged, _ = cmd.Flags().GetBool("merged")
		which.all, _ = cmd.Flags().GetBool("all")
		which.yes, _ = cmd.Flags().GetBool("yes")
		return deleteWorktrees(cmd.Context(), cmd.OutOrStdout(), dir, which)
	},
}

func init() {
	worktreesDeleteCmd.Flags().Bool("merged", false, "Delete those with nothing uncommitted and all commits in the main branch")
	worktreesDeleteCmd.Flags().Bool("all", false, "Delete all but the one you are in and those that are locked")
	worktreesDeleteCmd.Flags().Bool("yes", false, "Delete them even if work is lost")
	worktreesCmd.AddCommand(worktreesDeleteCmd)
	rootCmd.AddCommand(worktreesCmd)
}

// deletion says which worktrees to delete: those with the names, or all, or the merged ones.
type deletion struct {
	names            []string
	merged, all, yes bool
}

func deleteWorktrees(ctx context.Context, out io.Writer, dir string, d deletion) error {
	ways := 0
	for _, used := range []bool{len(d.names) > 0, d.merged, d.all} {
		if used {
			ways++
		}
	}
	if ways != 1 {
		return errors.New("name the worktrees to delete, or use either --merged or --all")
	}
	list, err := inspectWorktrees(ctx, dir)
	if err != nil {
		return err
	}
	which := list.Deletable(d.merged)
	if len(d.names) > 0 {
		if which, err = namedWorktrees(list, d.names); err != nil {
			return err
		}
	}
	if len(which) == 0 {
		_, err := fmt.Fprintln(out, "There is no worktree to delete.")
		return err
	}
	if list.LosesWork(which) && !d.yes {
		var text strings.Builder
		for _, i := range which {
			w := list.Worktrees[i]
			fmt.Fprintf(&text, "%s: %s\n", w.Name(), list.DescribeState(w))
		}
		return errors.New(text.String() + list.DescribeDelete(which) + " Add --yes to do it")
	}
	deleted, err := list.Delete(ctx, which, !slices.ContainsFunc(which, func(i int) bool { return !list.Finished(list.Worktrees[i]) }))
	_, failed := fmt.Fprintf(out, "Deleted %d of %d. Branches stay.\n", deleted, len(which))
	return errors.Join(err, failed)
}

// namedWorktrees finds worktrees by their branch or folder. Those inside of others come first.
func namedWorktrees(list app.WorktreeList, names []string) ([]int, error) {
	var found []int
	for _, name := range names {
		folder, err := filepath.Abs(name)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(list.Worktrees, func(w app.ProjectWorktree) bool { return w.Branch == name || w.Root == folder })
		if at < 0 {
			if at = list.At(folder); at >= 0 && !isFolder(folder, list.Worktrees[at].Root) {
				at = -1
			}
		}
		if at < 0 {
			return nil, fmt.Errorf("no worktree has the branch or folder %s. Run muxon worktrees to see them", name)
		}
		if !slices.Contains(found, at) {
			found = append(found, at)
		}
	}
	can := list.Deletable(false)
	for _, at := range found {
		if why := list.Keeps(at); why != "" && !slices.Contains(can, at) {
			return nil, fmt.Errorf("%s can't be deleted. %s", list.Worktrees[at].Name(), why)
		}
	}
	return slices.DeleteFunc(can, func(i int) bool { return !slices.Contains(found, i) }), nil
}

func isFolder(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// inspectWorktrees lists the worktrees with all that can be found out.
func inspectWorktrees(ctx context.Context, dir string) (app.WorktreeList, error) {
	list, err := app.Worktrees(ctx, dir, false)
	if err != nil {
		msg := app.DescribeWorktreesError(err)
		if errors.Is(err, app.ErrUntrusted) {
			msg += " Run muxon trust add " + dir
		}
		return app.WorktreeList{}, exitError{code: 3, msg: msg}
	}
	list.Inspect(ctx, func(i int, w app.ProjectWorktree) { list.Worktrees[i] = w })
	return list, ctx.Err()
}

func listWorktrees(ctx context.Context, out io.Writer, dir string, asJSON bool) error {
	list, err := inspectWorktrees(ctx, dir)
	if err != nil {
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
