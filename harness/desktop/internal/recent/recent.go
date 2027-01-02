// Package recent remembers how the user left the desktop app: the projects that were
// opened, which of them are collapsed, and the panel.
package recent

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log/slog"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/reach"
)

const (
	fileName = "desktop.json"
	most     = 20
)

// editing keeps two changes of the file from overwriting each other, and the file from being read
// while it is replaced, which fails on Windows.
var editing sync.Mutex

type file struct {
	Projects []string `json:"projects"`
	// Collapsed holds those of Projects that are collapsed, [app.NoProjectFolder] if the chats
	// without a project are, and no other folders.
	Collapsed []string `json:"collapsed,omitempty"`
	// Paths has the path without links of each of Projects that is listed by another name, such as
	// a link, a short name or one in other letters. Its sessions are stored under that path, which
	// nobody can find out while its drive does not answer.
	Paths map[string]string `json:"paths,omitempty"`
	Panel Panel             `json:"panel,omitzero"`
}

// Panel is how the user left the panel beside the chat.
type Panel struct {
	Open bool `json:"open,omitempty"`
	// Width is in logical pixels. It is 0 until the user changes the width.
	Width float64 `json:"width,omitempty"`
}

// LastPanel returns what [SavePanel] saved.
func LastPanel() (Panel, error) {
	f, err := load()
	return f.Panel, err
}

// SavePanel remembers how the panel is.
func SavePanel(panel Panel) error {
	return edit(func(f *file) { f.Panel = panel })
}

// Projects returns the folders of the projects, in the order the user put them in.
func Projects() ([]string, error) {
	f, err := load()
	return f.Projects, err
}

// Collapsed returns those of [Projects] whose sessions are hidden, and [app.NoProjectFolder] if
// those of the chats without a project are.
func Collapsed() ([]string, error) {
	f, err := load()
	return f.Collapsed, err
}

// SetCollapsed hides the sessions of folder, which is one of [Projects] or
// [app.NoProjectFolder], or shows them again.
func SetCollapsed(folder string, collapsed bool) error {
	return edit(func(f *file) {
		f.Collapsed = without(f.Collapsed, folder)
		if collapsed {
			f.Collapsed = append(f.Collapsed, folder)
		}
	})
}

// load is read for who does not hold editing.
func load() (file, error) {
	editing.Lock()
	defer editing.Unlock()
	return read()
}

// read needs editing.
func read() (file, error) {
	path, err := location()
	if err != nil {
		return file{}, err
	}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is always in muxon's home folder
	if errors.Is(err, fs.ErrNotExist) {
		return file{}, nil
	}
	if err != nil {
		return file{}, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return file{}, err
	}
	for folder, resolved := range f.Paths {
		reach.Remember(folder, resolved)
	}
	return f, nil
}

// paths is what [file.Paths] should have, as far as muxon knows.
func (f *file) paths() map[string]string {
	paths := map[string]string{}
	for _, folder := range f.Projects {
		if resolved := reach.Resolved(folder); resolved != filepath.Clean(folder) {
			paths[folder] = resolved
		}
	}
	return paths
}

// Learn keeps for the next start what [reach.Look] found out about the paths of the projects.
func Learn() error {
	f, err := load()
	if err != nil || maps.Equal(f.Paths, f.paths()) {
		return err
	}
	return edit(func(*file) {})
}

// Add puts folder last in the list if it is not there yet, and shows its sessions.
// Opening a project that is already in the list keeps its place. [app.NoProjectFolder] is no
// project, so it stays out of the list. Add looks at the folders, so it must not run on the UI
// thread.
func Add(folder string) error {
	look(folder)
	return edit(func(f *file) {
		f.Collapsed = without(f.Collapsed, folder)
		if app.KnownNoProject(folder) || slices.ContainsFunc(f.Projects, func(other string) bool { return Same(other, folder) }) {
			return
		}
		if len(f.Projects) >= most {
			f.Projects = f.Projects[:most-1]
		}
		f.Projects = append(f.Projects, folder)
	})
}

// Move puts folder at index to of the list, where 0 is the top, and shifts the
// projects between there and where it was.
func Move(folder string, to int) error {
	return edit(func(f *file) {
		from := slices.IndexFunc(f.Projects, func(other string) bool { return Same(other, folder) })
		if from < 0 || to < 0 {
			return
		}
		to = min(to, len(f.Projects)-1)
		if from == to {
			return
		}
		moved := f.Projects[from]
		f.Projects = slices.Delete(f.Projects, from, from+1)
		f.Projects = slices.Insert(f.Projects, to, moved)
	})
}

// Remove takes folder off the list. The folder itself stays.
func Remove(folder string) error {
	return edit(func(f *file) { f.Projects = without(f.Projects, folder) })
}

// Same reports whether a and b are the same folder, as far as muxon knows: see [reach.Same].
func Same(a, b string) bool { return reach.Same(a, b) }

// look finds out which folders folder and the projects are, for [Same]. It does not wait long for
// one that does not answer.
func look(folder string) {
	projects, err := Projects()
	if err != nil {
		slog.Warn("read the recent projects", "err", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), reach.Patience)
	defer cancel()
	var looking sync.WaitGroup
	for _, each := range append(projects, folder) {
		if _, known := reach.Last(each); !known || each == folder {
			looking.Go(func() { _, _ = reach.Look(ctx, each) })
		}
	}
	looking.Wait()
}

// SetCollapsedAll hides the sessions of every project in [Projects] and those of the chats
// without a project, or shows them again.
func SetCollapsedAll(collapsed bool) error {
	return edit(func(f *file) {
		if collapsed {
			f.Collapsed = slices.Clone(f.Projects)
			if chats, err := app.NoProjectFolder(); err == nil {
				f.Collapsed = append(f.Collapsed, chats)
			}
			return
		}
		f.Collapsed = nil
	})
}

func without(folders []string, folder string) []string {
	return slices.DeleteFunc(folders, func(other string) bool { return Same(other, folder) })
}

// edit changes the file, and keeps what change leaves alone. A file that cannot be read
// is replaced, because everything in it is only a convenience.
func edit(change func(*file)) error {
	editing.Lock()
	defer editing.Unlock()
	path, err := location()
	if err != nil {
		return err
	}
	f, err := read()
	if err != nil {
		f = file{}
	}
	change(&f)
	f.Collapsed = slices.DeleteFunc(f.Collapsed, func(folder string) bool { return !slices.Contains(f.Projects, folder) && !app.KnownNoProject(folder) })
	f.Paths = f.paths()
	raw, err := json.MarshalIndent(f, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	temp, err := os.CreateTemp(filepath.Dir(path), fileName+".*")
	if err != nil {
		return err
	}
	_, err = temp.Write(append(raw, '\n'))
	err = errors.Join(err, temp.Close())
	if err == nil {
		err = os.Rename(temp.Name(), path)
	}
	if err != nil {
		return errors.Join(err, os.Remove(temp.Name()))
	}
	return nil
}

func location() (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, fileName), nil
}
