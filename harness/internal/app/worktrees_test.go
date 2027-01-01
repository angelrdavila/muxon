package app

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/worktree"
)

// inspected lists the worktrees of a folder with all that can be found out.
func inspected(t *testing.T, folder string) WorktreeList {
	t.Helper()
	list, err := Worktrees(t.Context(), folder, false)
	if err != nil {
		t.Fatal(err)
	}
	list.Inspect(t.Context(), func(i int, w ProjectWorktree) { list.Worktrees[i] = w })
	return list
}

func TestWorktreesOfAProject(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	put(t, project, "a.zz", "changed\n")
	first := openIn(t, OpenOptions{Workspace: project})
	busy(t, first, "Paint it blue")
	made := newWorktree(t, WorktreeOptions{Project: project})
	busy(t, openIn(t, OpenOptions{Workspace: project, Worktree: made}), "Paint it red")
	put(t, made.Folder, "b.zz", "new\n")
	inGit(t, made.Folder, "add", "b.zz")
	inGit(t, made.Folder, "commit", "-q", "-m", "x")
	foreign := filepath.Join(project, "inside")
	inGit(t, project, "worktree", "add", "-q", "--detach", foreign)
	put(t, foreign, "c.zz", strings.Repeat("x", 3000))
	gone := filepath.Join(t.TempDir(), "gone")
	inGit(t, project, "worktree", "add", "-q", "-b", "gone", gone)
	if err := os.RemoveAll(gone); err != nil {
		t.Fatal(err)
	}

	for _, from := range []string{project, made.Folder} {
		list := inspected(t, from)
		if len(list.Worktrees) != 4 || list.Base.Name != "main" || !list.Worktrees[0].Main {
			t.Fatalf("from %s: %+v", from, list)
		}
		if at := list.At(filepath.Join(from, "not", "there")); at < 0 || !sameFolder(list.Worktrees[at].Root, from) {
			t.Errorf("At(%s) = %d", from, at)
		}
		for folder, want := range map[string]struct{ name, state, sessions string }{
			project:     {"main", "2 uncommitted files", "“Paint it blue”"},
			made.Folder: {made.Branch, "Nothing uncommitted · 1 commit not in main", "“Paint it red”"},
			foreign:     {"no branch, at ", "1 uncommitted file · All commits in main", ""},
		} {
			w := list.Worktrees[list.At(folder)]
			if !strings.HasPrefix(w.Name(), want.name) || list.DescribeState(w) != want.state || w.DescribeSessions() != want.sessions {
				t.Errorf("%s: %q, %q, %q, want %+v", folder, w.Name(), list.DescribeState(w), w.DescribeSessions(), want)
			}
			if w.Usage == nil || w.Usage.Bytes == 0 || !strings.HasSuffix(w.DescribeUsage(time.Now()), " · Changed just now") {
				t.Errorf("%s: %q, %+v", folder, w.DescribeUsage(time.Now()), w.Usage)
			}
		}
		if size := list.Worktrees[list.At(foreign)].Usage.Bytes; size < 3000 || size > 4000 {
			t.Errorf("the worktree inside the project has %d bytes", size)
		}
		text := list.Describe()
		for _, want := range []string{"3 worktrees · ", " · 1 with uncommitted files · 1 with commits not in main · 1 without a folder"} {
			if !strings.Contains(text, want) {
				t.Errorf("Describe() = %q, want %q", text, want)
			}
		}
	}
	list, err := first.Worktrees(t.Context())
	if err != nil || len(list.Worktrees) != 4 || list.DescribeState(list.Worktrees[0]) != "Checking…" || list.Worktrees[0].DescribeUsage(time.Now()) != "Measuring…" {
		t.Errorf("before the inspection: %+v, %v", list, err)
	}
	stopped, cancel := context.WithCancel(t.Context())
	cancel()
	list.Inspect(stopped, func(i int, _ ProjectWorktree) { t.Errorf("told about %d after a stop", i) })
}

func TestWorktreesNeedTrustAndGit(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	made := newWorktree(t, WorktreeOptions{Project: project})
	other := filepath.Join(t.TempDir(), "other")
	inGit(t, project, "worktree", "add", "-q", "--detach", other)
	for folder, want := range map[string]error{project: nil, made.Folder: nil, other: ErrUntrusted, t.TempDir(): git.ErrNoRepository} {
		if _, err := Worktrees(t.Context(), folder, false); !errors.Is(err, want) {
			t.Errorf("Worktrees(%s) = %v, want %v", folder, err, want)
		}
	}
	if _, err := Worktrees(t.Context(), other, true); err != nil {
		t.Errorf("with trust for now: %v", err)
	}
	for err, want := range map[error]string{ErrUntrusted: "that you trust", git.ErrNoRepository: "not in a git repository", git.ErrNotInstalled: "did not find the git program", errors.New("zorp"): "could not be listed: zorp"} {
		if got := DescribeWorktreesError(err); !strings.Contains(got, want) {
			t.Errorf("DescribeWorktreesError(%v) = %q", err, got)
		}
	}
}

func TestDescribeAWorktree(t *testing.T) {
	t.Parallel()
	now := time.Date(2030, 5, 17, 12, 0, 0, 0, time.UTC)
	var list WorktreeList
	state := func(uncommitted int, incomplete string) *WorktreeState {
		return &WorktreeState{Uncommitted: uncommitted, Incomplete: incomplete}
	}
	at := git.Checkout{Commit: "c"}
	for want, w := range map[string]ProjectWorktree{
		"The folder is gone": {Checkout: git.Checkout{Gone: true}},
		"The folder is not there, and git keeps the worktree because it is locked": {Checkout: git.Checkout{Gone: true, Locked: true}},
		"Could not be checked: zorp":                  {Checkout: at, StateErr: errors.New("zorp")},
		"Nothing uncommitted":                         {Checkout: at, State: state(0, "")},
		"Nothing uncommitted, maybe not all: zorp":    {Checkout: at, State: state(0, "zorp")},
		"12 uncommitted files · No commit yet":        {State: state(12, "")},
		"1 uncommitted file, maybe not all: a folder": {Checkout: at, State: state(1, "a folder")},
	} {
		if got := list.DescribeState(w); got != want {
			t.Errorf("DescribeState(%+v) = %q, want %q", w, got, want)
		}
	}
	for want, w := range map[string]ProjectWorktree{
		"":                            {Checkout: git.Checkout{Gone: true}},
		"Could not be measured: zorp": {UsageErr: errors.New("zorp")},
		"0 bytes":                     {Usage: &worktree.Usage{}},
		"At least 2 kB · Changed 1 day ago": {
			Usage: &worktree.Usage{Bytes: 2000, Partial: true, Changed: now.Add(-25 * time.Hour)},
		},
	} {
		if got := w.DescribeUsage(now); got != want {
			t.Errorf("DescribeUsage(%+v) = %q, want %q", w.Usage, got, want)
		}
	}
	for want, sessions := range map[string][]SessionInfo{
		"":                       nil,
		"Session without a goal": {{ID: "1"}},
		"“Zorp” (archived)":      {{ID: "1", Title: "Zorp", Archived: true}},
		"“Zorp” and 2 more":      {{ID: "1", Title: "Zorp"}, {ID: "2"}, {ID: "3"}},
	} {
		if got := (ProjectWorktree{Sessions: sessions}).DescribeSessions(); got != want {
			t.Errorf("DescribeSessions() = %q, want %q", got, want)
		}
	}
	if got := list.Describe(); !strings.HasPrefix(got, "No worktrees") {
		t.Errorf("Describe() of nothing = %q", got)
	}
}

func TestSizeAndAgo(t *testing.T) {
	t.Parallel()
	for bytes, want := range map[int64]string{0: "0 bytes", 1: "1 byte", 999: "999 bytes", 1000: "1 kB", 1550: "1.6 kB", 999_960: "1 MB", 16_200_000: "16.2 MB", 3_000_000_000: "3 GB", 5e15: "5000 TB"} {
		if got := Size(bytes); got != want {
			t.Errorf("Size(%d) = %q, want %q", bytes, got, want)
		}
	}
	now := time.Date(2030, 5, 17, 12, 0, 0, 0, time.UTC)
	for past, want := range map[time.Duration]string{
		-time.Hour: "just now", 59 * time.Second: "just now", time.Minute: "1 minute ago", 59 * time.Minute: "59 minutes ago",
		time.Hour: "1 hour ago", 23 * time.Hour: "23 hours ago", 24 * time.Hour: "1 day ago", 6 * 24 * time.Hour: "6 days ago", 7 * 24 * time.Hour: "May 10, 2030",
	} {
		if got := Ago(now.Add(-past), now); got != want {
			t.Errorf("Ago(%s) = %q, want %q", past, got, want)
		}
	}
	if got := Ago(time.Time{}, now); got != "" {
		t.Errorf("Ago() without a time = %q", got)
	}
}
