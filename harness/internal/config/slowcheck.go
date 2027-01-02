package config

import (
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"time"
)

// slowCheckAge is how long muxon remembers that a check is too slow. Then it tries again,
// because the check may have hung for a reason that is gone.
const slowCheckAge = 7 * 24 * time.Hour

var slowChecksFile sync.Mutex

// slowCheck is a check that did not finish within Limit.
type slowCheck struct {
	Command string        `json:"command"`
	Limit   time.Duration `json:"limit"`
	At      time.Time     `json:"at"`
}

// slowChecks has the checks of each project.
type slowChecks map[string][]slowCheck

func slowChecksPath() (string, error) {
	home, err := MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "slow-checks.json"), nil
}

func loadSlowChecks() (slowChecks, error) {
	path, err := slowChecksPath()
	if err != nil {
		return nil, err
	}
	b, err := os.ReadFile(path) //nolint:gosec // G304: fixed name in the muxon home
	if errors.Is(err, fs.ErrNotExist) {
		return slowChecks{}, nil
	}
	if err != nil {
		return nil, err
	}
	all := slowChecks{}
	err = json.Unmarshal(b, &all)
	return all, err
}

func (c slowCheck) applies(command string, limit time.Duration) bool {
	return c.Command == command && c.Limit >= limit && time.Since(c.At) < slowCheckAge
}

// IsSlowCheck reports whether command lately took longer than limit in a project. project
// is called only when a check like it is known.
func IsSlowCheck(project func() string, command string, limit time.Duration) bool {
	slowChecksFile.Lock()
	all, err := loadSlowChecks()
	slowChecksFile.Unlock()
	if err != nil {
		return false
	}
	known := false
	for _, checks := range all {
		for _, c := range checks {
			known = known || c.applies(command, limit)
		}
	}
	if !known {
		return false
	}
	for _, c := range all[project()] {
		if c.applies(command, limit) {
			return true
		}
	}
	return false
}

// SetSlowCheck remembers that command took longer than limit in a project, or with slow
// unset that it did not.
func SetSlowCheck(project, command string, limit time.Duration, slow bool) error {
	slowChecksFile.Lock()
	defer slowChecksFile.Unlock()
	all, err := loadSlowChecks()
	var broken *json.SyntaxError
	if err != nil && !errors.As(err, &broken) {
		return err
	}
	kept := slowChecks{}
	for name, checks := range all {
		for _, c := range checks {
			if time.Since(c.At) < slowCheckAge && (name != project || c.Command != command) {
				kept[name] = append(kept[name], c)
			}
		}
	}
	if slow {
		kept[project] = append(kept[project], slowCheck{Command: command, Limit: limit, At: time.Now()})
	}
	path, err := slowChecksPath()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return err
	}
	b, err := json.MarshalIndent(kept, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(filepath.Dir(path), "slow-checks-*.new")
	if err != nil {
		return err
	}
	_, err = tmp.Write(append(b, '\n'))
	if err := errors.Join(err, tmp.Close()); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	if err := os.Rename(tmp.Name(), path); err != nil {
		_ = os.Remove(tmp.Name())
		return err
	}
	return nil
}
