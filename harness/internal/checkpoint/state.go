package checkpoint

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
)

const (
	kindAbsent  = "absent"
	kindFile    = "file"
	kindDir     = "dir"
	kindSymlink = "symlink"
	// kindOther is something that can't be copied, such as a socket or a Windows
	// junction. It is noticed, but never removed or restored.
	kindOther = "other"
)

// state is what was at a path at one moment.
type state struct {
	Kind string      `json:"kind"`
	Mode os.FileMode `json:"mode,omitempty"`
	Hash string      `json:"hash,omitempty"`
	Link string      `json:"link,omitempty"`
	// Blob names the copy of a file in the checkpoint's folder.
	Blob string `json:"blob,omitempty"`
}

func (s state) same(other state) bool {
	return s.Kind == other.Kind && s.Hash == other.Hash && s.Link == other.Link
}

func lookAt(abs string) (state, error) {
	info, err := os.Lstat(abs)
	if errors.Is(err, fs.ErrNotExist) {
		return state{Kind: kindAbsent}, nil
	}
	if err != nil {
		return state{}, err
	}
	switch {
	case info.IsDir():
		return state{Kind: kindDir, Mode: info.Mode().Perm()}, nil
	case info.Mode()&fs.ModeSymlink != 0:
		link, err := os.Readlink(abs)
		return state{Kind: kindSymlink, Link: link}, err
	case info.Mode().IsRegular():
		hash, err := hashFile(abs)
		return state{Kind: kindFile, Mode: info.Mode().Perm(), Hash: hash}, err
	default:
		return state{Kind: kindOther}, nil
	}
}

// restore puts the state back at abs, with file content from blobDir.
func (s state) restore(abs, blobDir string) error {
	if s.Kind == kindDir {
		return os.MkdirAll(abs, s.Mode|0o700)
	}
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err != nil {
		return err
	}
	if s.Kind == kindSymlink {
		if err := os.Remove(abs); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		return os.Symlink(s.Link, abs)
	}
	content, err := os.ReadFile(filepath.Join(blobDir, s.Blob))
	if err != nil {
		return err
	}
	return writeAtomic(abs, content, s.Mode)
}

func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		return "", err
	}
	defer f.Close()
	h := sha256.New()
	if _, err := io.Copy(h, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

func copyFile(src, dest string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dest, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func writeAtomic(path string, content []byte, mode os.FileMode) error {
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
