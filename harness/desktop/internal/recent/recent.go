// Package recent remembers the projects that the user opened in the desktop app.
package recent

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
)

const (
	fileName = "desktop.json"
	most     = 20
)

type file struct {
	Projects []string `json:"projects"`
}

// Projects returns the folders of the projects, the last opened one first.
func Projects() ([]string, error) {
	path, err := location()
	if err != nil {
		return nil, err
	}
	raw, err := os.ReadFile(path) //nolint:gosec // G304: the path is always in muxon's home folder
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return nil, err
	}
	return f.Projects, nil
}

// Add puts folder first in the list.
func Add(folder string) error {
	return edit(func(folders []string) []string {
		folders = append([]string{folder}, without(folders, folder)...)
		return folders[:min(len(folders), most)]
	})
}

// Remove takes folder off the list. The folder itself stays.
func Remove(folder string) error {
	return edit(func(folders []string) []string { return without(folders, folder) })
}

// Same reports whether a and b are the same folder, also when their names differ,
// such as in upper and lower case on some systems.
func Same(a, b string) bool {
	if a == b {
		return true
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

func without(folders []string, folder string) []string {
	return slices.DeleteFunc(folders, func(other string) bool { return Same(other, folder) })
}

// edit changes the list. A file that cannot be read is replaced, because the list
// is only a convenience.
func edit(change func([]string) []string) error {
	path, err := location()
	if err != nil {
		return err
	}
	folders, err := Projects()
	if err != nil {
		folders = nil
	}
	raw, err := json.MarshalIndent(file{Projects: change(folders)}, "", "  ")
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
