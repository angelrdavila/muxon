// Package atomicfile replaces files in one step.
package atomicfile

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"time"
)

// Write replaces the file at path, whose folder must exist. Another program reads the old
// content or the new, never half of it. If Write fails, the old file stays. Windows refuses
// to replace a file that another program has open.
func Write(path string, content []byte, mode os.FileMode) error {
	tmp, err := os.CreateTemp(filepath.Dir(path), ".muxon-write-*")
	if err != nil {
		return err
	}
	_, err = tmp.Write(content)
	err = errors.Join(err, tmp.Close())
	if err == nil {
		err = os.Chmod(tmp.Name(), mode)
	}
	if err == nil {
		err = os.Rename(tmp.Name(), path)
	}
	if err != nil {
		_ = os.Remove(tmp.Name())
	}
	return err
}

// Patiently tries again for a moment while do fails. Windows refuses to replace a file while
// another program or session reads it, and to read one that is being replaced.
func Patiently(do func() error) error {
	const wait, pause = time.Second, 5 * time.Millisecond
	began := time.Now()
	for {
		err := do()
		if err == nil || errors.Is(err, fs.ErrNotExist) || time.Since(began) > wait {
			return err
		}
		time.Sleep(pause)
	}
}
