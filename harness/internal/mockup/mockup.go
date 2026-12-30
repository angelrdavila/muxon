// Package mockup knows the folder of a workspace that mock-ups are in.
//
// The rest of .muxon is muxon's own data. This folder holds work of the model that the
// user looks at, so tools find it and undo covers it. The project's check does not cover
// it, and git leaves it out.
package mockup

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
)

// Dir is the folder with the mock-ups, relative to the workspace and with slashes. Each
// mock-up has a folder of its own in it.
const Dir = ".muxon/mockups"

// IgnoreFile keeps the mock-ups out of commits. It is muxon's own file, not part of a
// mock-up.
const IgnoreFile = Dir + "/.gitignore"

// Skill is the name of the skill that says how to make and change a mock-up.
const Skill = "mockup"

// Named reports whether a path of the workspace is [Dir] or below it by its name. A link
// on the way can still lead elsewhere. See [Contains].
func Named(rel string) bool {
	rel = path.Clean(filepath.ToSlash(rel))
	return rel == Dir || strings.HasPrefix(rel, Dir+"/")
}

// Name returns the name of the mock-up that a path of the workspace belongs to, which is the
// first folder or file below [Dir]. It is empty for every other path.
func Name(rel string) string {
	rest, ok := strings.CutPrefix(path.Clean(filepath.ToSlash(rel)), Dir+"/")
	if !ok {
		return ""
	}
	name, _, _ := strings.Cut(rest, "/")
	return name
}

// Contains reports whether whoever creates, replaces or removes a path of the workspace
// changes only [Dir]. It follows the links on the way to the path, not one at the path
// itself. It is false if that can't be told.
func Contains(root, rel string) bool {
	if !filepath.IsLocal(filepath.FromSlash(rel)) || !Named(rel) || path.Clean(filepath.ToSlash(rel)) == Dir {
		return false
	}
	root, err := filepath.EvalSymlinks(root)
	if err != nil {
		return false
	}
	parent, err := location(filepath.Join(root, filepath.Dir(filepath.FromSlash(rel))))
	if err != nil {
		return false
	}
	folder, err := filepath.Rel(root, parent)
	return err == nil && Named(folder)
}

// location follows the links in the path of a folder, which may be missing.
func location(dir string) (string, error) {
	switch _, err := os.Lstat(dir); {
	case err == nil:
		return filepath.EvalSymlinks(dir)
	case !errors.Is(err, fs.ErrNotExist) || filepath.Dir(dir) == dir:
		return "", err
	}
	parent, err := location(filepath.Dir(dir))
	return filepath.Join(parent, filepath.Base(dir)), err
}

// KeepOutOfCommits writes [IgnoreFile], unless there is one.
func KeepOutOfCommits(root string) error {
	file, err := os.OpenFile(filepath.Join(root, filepath.FromSlash(IgnoreFile)), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return nil
	}
	if err != nil {
		return err
	}
	_, err = file.WriteString("*\n")
	return errors.Join(err, file.Close())
}
