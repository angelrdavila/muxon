package turns

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const long = Long + time.Second

func neverWaits(t *testing.T) func() { return func() { t.Error("the command waits") } }

// takeAll takes every turn, as the commands of other sessions do.
func takeAll(t *testing.T) []func() {
	t.Helper()
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv(subproc.YieldsEnv, "")
	var releases []func()
	for range Most {
		release, err := Take(t.Context(), long, neverWaits(t))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(release)
		releases = append(releases, release)
	}
	return releases
}

func TestALongCommandWaitsForATurn(t *testing.T) {
	releases := takeAll(t)
	waits, started := make(chan struct{}, 2), make(chan func(), 1)
	go func() {
		release, err := Take(t.Context(), long, func() { waits <- struct{}{} })
		if err != nil {
			t.Error(err)
		}
		started <- release
	}()
	<-waits
	select {
	case <-started:
		t.Fatal("more commands than allowed run at once")
	case <-time.After(3 * lookEvery):
	}
	releases[0]()
	releases[0]()
	(<-started)()
	if len(waits) != 0 {
		t.Error("the user is told twice")
	}
	release, err := Take(t.Context(), long, neverWaits(t))
	if err != nil {
		t.Fatal(err)
	}
	release()
}

func TestAStoppedGoalNoLongerWaits(t *testing.T) {
	takeAll(t)
	ctx, cancel := context.WithCancel(t.Context())
	release, err := Take(ctx, long, cancel)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("Take() = %v, want %v", err, context.Canceled)
	}
	release()
}

func TestSomeCommandsNeverWait(t *testing.T) {
	for name, tt := range map[string]struct {
		limit  time.Duration
		change func(t *testing.T)
	}{
		"a short one": {limit: Long},
		"one inside a command that may have a turn": {limit: long, change: func(t *testing.T) { t.Setenv(subproc.YieldsEnv, "1") }},
		"without a folder for turns": {limit: long, change: func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "file")
			if err := os.WriteFile(file, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			t.Setenv("MUXON_HOME", file)
		}},
	} {
		t.Run(name, func(t *testing.T) {
			takeAll(t)
			if tt.change != nil {
				tt.change(t)
			}
			release, err := Take(t.Context(), tt.limit, neverWaits(t))
			if err != nil {
				t.Error(err)
			}
			release()
		})
	}
}
