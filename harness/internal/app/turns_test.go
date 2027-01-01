package app

import (
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/turns"
)

// TestSetupWaitsForItsTurn has other sessions run long commands while a worktree is set up.
func TestSetupWaitsForItsTurn(t *testing.T) {
	for _, stop := range []bool{false, true} {
		t.Setenv(subproc.YieldsEnv, "")
		project := setupProject(t, "work", "")
		w := newWorktree(t, WorktreeOptions{Project: project})
		s := openIn(t, OpenOptions{Workspace: project, Worktree: w})
		var releases []func()
		for range turns.Most {
			release, err := turns.Take(t.Context(), time.Hour, func() { t.Error("a turn is left over from before") })
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
			releases = append(releases, release)
		}
		events := watch(t, s)
		if err := send(t, s, "go", answer("Yes.")); err != nil {
			t.Fatal(err)
		}
		seen := until(t, events, isKind[CommandWaits])
		if waits := seen[len(seen)-1].(CommandWaits); waits.Started || !strings.HasPrefix(waits.Describe(), "Waiting to run ") {
			t.Errorf("first %+v", waits)
		}
		if exists(t, filepath.Join(w.Folder, "prepared")) {
			t.Error("the command did not wait")
		}
		if stop {
			s.Cancel()
		} else {
			releases[0]()
			seen = until(t, events, isKind[CommandWaits])
			if waits := seen[len(seen)-1].(CommandWaits); !waits.Started || waits.Waited <= 0 {
				t.Errorf("then %+v", waits)
			}
		}
		seen = until(t, events, isKind[GoalFinished])
		if got := setups(seen); stop == (len(got) == 1) {
			t.Errorf("stopped %t: setups = %+v", stop, got)
		}
		if out := seen[len(seen)-1].(GoalFinished).Outcome; stop != (out.State == director.StateCancelled) {
			t.Errorf("stopped %t: the goal ended with %+v", stop, out)
		}
		for _, release := range releases {
			release()
		}
	}
}
