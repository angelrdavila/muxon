package session

import (
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"time"
)

// maxPicture bounds the size of a picture in bytes.
const maxPicture = 8 << 20

// SavePicture stores a PNG in the folder of a session, where [Delete] and [GC] remove it
// with the rest. It returns the path from the folder of the workspace, with slashes. Git
// ignores the picture, and no later one gets its name, also after the folder was removed.
func SavePicture(workspace, id string, png []byte) (string, error) {
	if err := CheckID(id); err != nil {
		return "", err
	}
	if len(png) > maxPicture {
		return "", fmt.Errorf("a picture of %d bytes is too large to save", len(png))
	}
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return "", err
	}
	defer func() { _ = root.Close() }()
	folder := path.Join(".muxon", "sessions", id, "screenshots")
	if err := root.MkdirAll(folder, 0o700); err != nil {
		return "", err
	}
	if err := root.WriteFile(path.Join(folder, ".gitignore"), []byte("*\n"), 0o600); err != nil {
		return "", err
	}
	for at := time.Now(); ; at = at.Add(time.Millisecond) {
		name := path.Join(folder, at.Format("2006-01-02-150405.000")+".png")
		file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if errors.Is(err, fs.ErrExist) {
			continue
		}
		if err != nil {
			return "", err
		}
		_, err = file.Write(png)
		if err := errors.Join(err, file.Close()); err != nil {
			return "", errors.Join(err, root.Remove(name))
		}
		return name, nil
	}
}

// ReadPicture returns what [SavePicture] stored at a path. It is an error when something
// else is there now.
func ReadPicture(workspace, name string) ([]byte, error) {
	root, err := os.OpenRoot(workspace)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	name = filepath.FromSlash(name)
	info, err := root.Lstat(name)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() || info.Size() > maxPicture {
		return nil, fmt.Errorf("%s is not a picture that muxon saved", name)
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, err
	}
	defer func() { _ = file.Close() }()
	return io.ReadAll(io.LimitReader(file, maxPicture))
}
