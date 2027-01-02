package secret

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/atomicfile"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
)

// turnWait is how long a change waits for one of another muxon.
const turnWait = 10 * time.Second

type list struct {
	Secrets []Secret `json:"secrets"`
}

// Path returns the file with the names and rules of the secrets, which may not exist.
func Path() (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Join(home, "secrets.json"), nil
}

func read() ([]Secret, error) {
	path, err := Path()
	if err != nil {
		return nil, err
	}
	var raw []byte
	err = atomicfile.Patiently(func() (err error) {
		raw, err = os.ReadFile(path) //nolint:gosec // G304: a file of the muxon home
		return err
	})
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var l list
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, err
	}
	return l.Secrets, nil
}

func write(all []Secret) error {
	path, err := Path()
	if err != nil {
		return err
	}
	raw, err := json.MarshalIndent(list{all}, "", "  ")
	if err != nil {
		return err
	}
	return atomicfile.Patiently(func() error { return atomicfile.Write(path, append(raw, '\n'), 0o600) })
}

// change runs do with the list while no other muxon changes it.
func change(do func(all []Secret) error) error {
	path, err := Path()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(filepath.Dir(path), "secrets.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), turnWait)
	defer cancel()
	if err := filelock.Lock(ctx, lock); err != nil {
		return err
	}
	all, err := read()
	if err != nil {
		return err
	}
	return do(all)
}

func newEntry(name string) string { return name + " " + rand.Text()[:12] }
