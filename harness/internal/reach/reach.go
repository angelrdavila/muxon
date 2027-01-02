// Package reach remembers what muxon found out about the folders of projects. A folder can be on
// a drive that answers late or not at all, and then every call of the system about it takes up to
// a minute. An interface asks [Last], [Same] and [Resolved], which answer at once from memory, and
// calls [Look] in the background to bring that up to date.
package reach

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// Patience is how long to wait for a folder before muxon says that it does not answer. The check
// itself goes on.
const Patience = 2 * time.Second

// Folder is what is known of a folder.
type Folder struct {
	// Err says why the folder could not be used when muxon last looked. It is nil if it could.
	Err error
	// Missing is set with Err if the folder is gone, but the one that it was in is there.
	Missing bool
	// Late is set while a check takes longer than [Patience].
	Late bool
	// Repository is set if the folder was in a git repository when it could last be used.
	Repository bool
}

// Usable reports whether the folder answers.
func (f Folder) Usable() bool { return f.Err == nil && !f.Late }

// entry is the memory of one folder, under one of its names.
type entry struct {
	known bool
	state Folder
	// info identifies the folder. It stays when the folder can't be reached any more, unless it
	// is missing.
	info fs.FileInfo
	// resolved is the path without links, and guessed is set if only the links say so.
	resolved string
	guessed  bool
	// check is the one that is going on, or nil.
	check *check
}

type check struct {
	began time.Time
	done  chan struct{}
}

// memory has what is known by the name of the folder. The functions of the system are fields, so
// that a test can replace them.
type memory struct {
	stat func(string) (fs.FileInfo, error)

	mu      sync.Mutex
	entries map[string]*entry
}

func newMemory(stat func(string) (fs.FileInfo, error)) *memory {
	return &memory{stat: stat, entries: map[string]*entry{}}
}

// shared is the memory of this program.
var shared = newMemory(os.Stat)

// Last returns what is known of a folder without asking the system. It reports false if nobody
// has looked yet, or if the first look is not over.
func Last(folder string) (Folder, bool) { return shared.last(folder) }

// Look finds out whether a folder can be used, and remembers the answer. It waits for it, so don't
// call it where the user waits. Calls for the same folder at the same time share one check, which
// goes on when ctx ends. The error is the one of ctx.
func Look(ctx context.Context, folder string) (Folder, error) { return shared.look(ctx, folder) }

// Away looks at all folders at once, and returns which of them don't answer within [Patience]. So
// one on a drive that is gone does not hold up the others.
func Away(ctx context.Context, folders []string) []string { return shared.away(ctx, folders) }

// Same reports whether a and b are the same folder, also when their names differ, such as through
// a link or in upper and lower case on some systems. It does not ask the system, so names that
// differ only count after a [Look] at both. The answer stays when the folder can't be reached any
// more.
func Same(a, b string) bool { return shared.same(a, b) }

// Resolved returns the path of a folder without links, as far as that is known without asking the
// system. Otherwise it returns the same name, cleaned up.
func Resolved(folder string) string { return shared.resolved(folder) }

// Remember says where the path of a folder led without links when the program last ran. That counts
// until the folder answers, so muxon knows it by its other names while it can't be reached.
func Remember(folder, resolved string) { shared.remember(folder, resolved) }

// key is the name under which a folder is remembered. A name with .. stays as it is, because
// what that means depends on links.
func key(folder string) string {
	if strings.Contains(folder, "..") {
		return folder
	}
	return filepath.Clean(folder)
}

func (m *memory) at(folder string) *entry {
	e := m.entries[key(folder)]
	if e == nil {
		e = &entry{}
		m.entries[key(folder)] = e
	}
	return e
}

func (e *entry) now() Folder {
	state := e.state
	state.Late = e.check != nil && time.Since(e.check.began) >= Patience
	return state
}

func (m *memory) last(folder string) (Folder, bool) {
	m.mu.Lock()
	defer m.mu.Unlock()
	e := m.entries[key(folder)]
	if e == nil {
		return Folder{}, false
	}
	return e.now(), e.known
}

func (m *memory) look(ctx context.Context, folder string) (Folder, error) {
	m.mu.Lock()
	e := m.at(folder)
	running := e.check
	if running == nil {
		running = &check{began: time.Now(), done: make(chan struct{})}
		e.check = running
		go m.find(folder, e, running)
	}
	m.mu.Unlock()
	var err error
	select {
	case <-running.done:
	case <-ctx.Done():
		err = ctx.Err()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	return e.now(), err
}

func (m *memory) away(ctx context.Context, folders []string) []string {
	ctx, cancel := context.WithTimeout(ctx, Patience)
	defer cancel()
	var looking sync.WaitGroup
	folders = slices.Compact(slices.Sorted(slices.Values(folders)))
	late := make(map[string]bool, len(folders))
	var mu sync.Mutex
	for _, folder := range folders {
		looking.Go(func() {
			found, err := m.look(ctx, folder)
			mu.Lock()
			defer mu.Unlock()
			late[folder] = err != nil || found.Err != nil && !found.Missing
		})
	}
	looking.Wait()
	return slices.DeleteFunc(folders, func(folder string) bool { return !late[folder] })
}

// find asks the system about a folder.
func (m *memory) find(folder string, e *entry, running *check) {
	m.mu.Lock()
	first := e.resolved == ""
	m.mu.Unlock()
	if first {
		go m.guess(folder, e)
	}
	found := entry{known: true}
	info, err := m.stat(folder)
	if err == nil {
		found.resolved, err = filepath.EvalSymlinks(folder)
	}
	if err == nil {
		if os.SameFile(info, info) {
			found.info = info
		}
		found.state.Repository = InRepository(found.resolved)
	} else {
		found.state = Folder{Err: err, Missing: m.missing(folder, err)}
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if err != nil {
		found.state.Repository = e.state.Repository
		found.resolved, found.guessed = e.resolved, e.guessed
		if !found.state.Missing {
			found.info = e.info
		}
	}
	*e = found
	close(running.done)
}

// missing reports whether err means that the folder is gone, and not that it is on a drive that
// is gone.
func (m *memory) missing(folder string, err error) bool {
	parent := filepath.Dir(folder)
	if !errors.Is(err, fs.ErrNotExist) || parent == folder {
		return false
	}
	if _, err := os.Lstat(folder); !errors.Is(err, fs.ErrNotExist) {
		return false
	}
	_, err = m.stat(parent)
	return err == nil
}

// mostLinks is how many links in a path are followed.
const mostLinks = 40

// guess follows the links in the path of a folder one by one. So it knows where a link on this
// computer leads, even if nothing answers there.
func (m *memory) guess(folder string, e *entry) {
	at := folder
	for range mostLinks {
		to, found := followed(at)
		if !found {
			return
		}
		at = to
		m.mu.Lock()
		if e.resolved == "" || e.guessed {
			e.resolved, e.guessed = at, true
		}
		m.mu.Unlock()
	}
}

// followed replaces the first link in a path, and reports whether there was one.
func followed(path string) (string, bool) {
	var parts []string
	for at := filepath.Clean(path); at != filepath.Dir(at); at = filepath.Dir(at) {
		parts = append(parts, at)
	}
	for i := len(parts) - 1; i >= 0; i-- {
		to, err := os.Readlink(parts[i])
		if err != nil {
			continue
		}
		if !filepath.IsAbs(to) {
			to = filepath.Join(filepath.Dir(parts[i]), to)
		}
		return filepath.Join(to, parts[0][len(parts[i]):]), true
	}
	return path, false
}

func (m *memory) same(a, b string) bool {
	if key(a) == key(b) {
		return true
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	one, other := m.entries[key(a)], m.entries[key(b)]
	if one == nil || other == nil || one.state.Missing || other.state.Missing {
		return false
	}
	if one.info != nil && other.info != nil {
		return os.SameFile(one.info, other.info)
	}
	return one.resolved != "" && one.resolved == other.resolved
}

func (m *memory) remember(folder, resolved string) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.at(folder); e.resolved == "" {
		e.resolved, e.guessed = resolved, true
	}
}

func (m *memory) resolved(folder string) string {
	m.mu.Lock()
	defer m.mu.Unlock()
	if e := m.entries[key(folder)]; e != nil && e.resolved != "" {
		return e.resolved
	}
	return key(folder)
}

// InRepository reports whether git would find a repository for folder. Git looks for
// the same name in the folder and in those above it.
func InRepository(folder string) bool {
	dir, err := filepath.EvalSymlinks(folder)
	if err != nil {
		return false
	}
	for {
		if _, err := os.Lstat(filepath.Join(dir, ".git")); err == nil {
			return true
		}
		above := filepath.Dir(dir)
		if above == dir {
			return false
		}
		dir = above
	}
}
