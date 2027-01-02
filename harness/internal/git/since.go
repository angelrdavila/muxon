package git

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
)

// Head returns the present commit of the repository that folder is in. The error is
// [ErrNoRepository] if there is none.
func Head(ctx context.Context, folder string) (string, error) {
	if !InRepository(folder) {
		return "", ErrNoRepository
	}
	out, _, err := run(ctx, folder, "", "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(string(out)), err
}

// CommonFolder returns the folder that all worktrees of a repository share.
func CommonFolder(ctx context.Context, folder string) (string, error) {
	if !InRepository(folder) {
		return "", ErrNoRepository
	}
	out, _, err := run(ctx, folder, "", "rev-parse", "--git-common-dir")
	if err != nil {
		return "", err
	}
	common := filepath.FromSlash(strings.TrimSuffix(string(out), "\n"))
	if !filepath.IsAbs(common) {
		common = filepath.Join(folder, common)
	}
	return filepath.EvalSymlinks(common)
}

// ChangedSince returns the files in folder that differ from a commit, also those that git
// does not track yet, as paths from folder with slashes. deleted are the ones that are gone.
func ChangedSince(ctx context.Context, folder, commit string) (files, deleted []string, err error) {
	out, _, err := run(ctx, folder, "", "diff", "--name-status", "-z", "--no-renames", "--relative", "--no-ext-diff", commit, "--")
	if err != nil {
		return nil, nil, err
	}
	fields := strings.Split(string(out), "\x00")
	for i := 0; i+1 < len(fields); i += 2 {
		if fields[i] == "D" {
			deleted = append(deleted, fields[i+1])
		} else {
			files = append(files, fields[i+1])
		}
	}
	out, _, err = run(ctx, folder, "", "ls-files", "-z", "--others", "--exclude-standard")
	if err != nil {
		return nil, nil, err
	}
	for name := range strings.SplitSeq(string(out), "\x00") {
		if name != "" {
			files = append(files, name)
		}
	}
	slices.Sort(files)
	return slices.Compact(files), deleted, nil
}
