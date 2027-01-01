package session

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const gcAge = 14 * 24 * time.Hour

const idTimeLayout = "20060102T150405Z"

// GC removes sessions that have been idle for 14 days, with their shadow refs.
// It returns how many directories and refs it removed.
func GC(workspace string, now time.Time) (int, error) {
	removed, err := gcSessions(workspace, now, gcAge)
	if err != nil {
		return len(removed), err
	}
	refs, err := gcShadowRefs(workspace, now, gcAge, removed)
	return len(removed) + refs, err
}

// lastChange returns the newest modification time at or below dir.
func lastChange(dir string) (time.Time, error) {
	var newest time.Time
	err := filepath.WalkDir(dir, func(_ string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		if info.ModTime().After(newest) {
			newest = info.ModTime()
		}
		return nil
	})
	return newest, err
}

func gcSessions(workspace string, now time.Time, olderThan time.Duration) (map[string]bool, error) {
	removed := map[string]bool{}
	dir := filepath.Join(workspace, ".muxon", "sessions")
	entries, err := os.ReadDir(dir)
	if err != nil {
		if os.IsNotExist(err) {
			return removed, nil
		}
		return removed, err
	}
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		path := filepath.Join(dir, e.Name())
		changed, err := lastChange(path)
		if err != nil {
			return removed, err
		}
		if now.Sub(changed) < olderThan {
			continue
		}
		if err := os.RemoveAll(path); err != nil {
			return removed, err
		}
		removed[e.Name()] = true
	}
	return removed, nil
}

// refExpired reports whether the refs of session id can go. removed holds the
// sessions whose directory was removed in this run.
func refExpired(workspace, id string, now time.Time, olderThan time.Duration, removed map[string]bool) bool {
	if removed[id] {
		return true
	}
	if _, err := os.Stat(filepath.Join(workspace, ".muxon", "sessions", id)); !os.IsNotExist(err) {
		return false
	}
	stamp, _, _ := strings.Cut(id, "-")
	started, err := time.Parse(idTimeLayout, stamp)
	return err == nil && now.Sub(started) >= olderThan
}

func gcShadowRefs(workspace string, now time.Time, olderThan time.Duration, sessions map[string]bool) (int, error) {
	if _, err := os.Stat(filepath.Join(workspace, ".git")); err != nil {
		return 0, nil
	}
	cmd := subproc.Command(context.Background(), "git", "for-each-ref", "--format=%(refname)", "refs/muxon/sessions")
	cmd.Dir = workspace
	out, err := cmd.Output()
	if err != nil {
		return 0, nil
	}
	removed := 0
	for _, line := range strings.Split(strings.TrimSpace(string(out)), "\n") {
		ref := strings.TrimSpace(line)
		rest, ok := strings.CutPrefix(ref, "refs/muxon/sessions/")
		if !ok {
			continue
		}
		id, _, _ := strings.Cut(rest, "/")
		if !refExpired(workspace, id, now, olderThan, sessions) {
			continue
		}
		del := subproc.Command(context.Background(), "git", "update-ref", "-d", ref)
		del.Dir = workspace
		if err := del.Run(); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}
