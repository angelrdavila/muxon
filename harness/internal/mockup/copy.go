package mockup

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"maps"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
)

// Limits of a mock-up that [Copy] copies. They keep a folder that is not one, such as
// installed packages, from being copied again and again.
const (
	maxFiles = 2000
	maxBytes = 200 << 20
)

// TooLargeError means that a mock-up is larger than muxon copies.
type TooLargeError struct{ Name string }

func (e *TooLargeError) Error() string {
	return fmt.Sprintf("the mock-up %s has more than %d files or %d MB", e.Name, maxFiles, maxBytes>>20)
}

// ErrElsewhere means that a link leads out of [Dir], so muxon does not touch what is there.
var ErrElsewhere = errors.New("a link leads out of the folder with the mock-ups")

// Names returns the names of the mock-ups in a workspace. Files of the system and of muxon,
// whose names start with a dot, are none.
func Names(root string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(root, filepath.FromSlash(Dir)))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	var names []string
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), ".") && (entry.IsDir() || entry.Type().IsRegular()) {
			names = append(names, entry.Name())
		}
	}
	return names, err
}

// markPrefix starts the line of [IgnoreFile] that says which copy the mock-ups are.
const markPrefix = "# muxon copy "

// Mark returns what [SetMark] set in a workspace. It is empty if the mock-ups there never had a
// mark, or were all deleted at once with it, for example by git clean.
func Mark(root string) string {
	text, err := os.ReadFile(filepath.Join(root, filepath.FromSlash(IgnoreFile)))
	if err != nil {
		return ""
	}
	for line := range strings.Lines(string(text)) {
		if mark, ok := strings.CutPrefix(line, markPrefix); ok {
			return strings.TrimSpace(mark)
		}
	}
	return ""
}

// SetMark marks the mock-ups of a workspace as copies of those with the same mark. The mark is
// in [IgnoreFile], because undo and the model leave that file alone.
func SetMark(root, mark string) error {
	if !Contains(root, IgnoreFile) {
		return ErrElsewhere
	}
	file := filepath.Join(root, filepath.FromSlash(IgnoreFile))
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return err
	}
	if err := KeepOutOfCommits(root); err != nil {
		return err
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	var out strings.Builder
	for line := range strings.Lines(string(text)) {
		if !strings.HasPrefix(line, markPrefix) {
			out.WriteString(strings.TrimRight(line, "\r\n") + "\n")
		}
	}
	out.WriteString(markPrefix + mark + "\n")
	return os.WriteFile(file, []byte(out.String()), 0o644)
}

// file is what is known about a file of a mock-up.
type file struct {
	info fs.FileInfo
	sum  string
}

// open returns the folder with the mock-ups of a workspace. Nothing outside it can be reached
// through what is returned.
func open(root, name string) (*os.Root, error) {
	if !Contains(root, Dir+"/"+name) {
		return nil, ErrElsewhere
	}
	return os.OpenRoot(filepath.Join(root, filepath.FromSlash(Dir)))
}

// files returns the regular files of a mock-up by their names, relative to the folder with the
// mock-ups. It leaves out links.
func files(in *os.Root, name string) (map[string]file, error) {
	found, bytes := map[string]file{}, int64(0)
	err := fs.WalkDir(in.FS(), name, func(at string, entry fs.DirEntry, err error) error {
		if err != nil {
			if at == name && errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if !entry.Type().IsRegular() {
			return nil
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if bytes += info.Size(); bytes > maxBytes || len(found) >= maxFiles {
			return &TooLargeError{Name: name}
		}
		sum, err := sumOf(in, at)
		found[at] = file{info: info, sum: sum}
		return err
	})
	return found, err
}

func sumOf(in *os.Root, name string) (string, error) {
	f, err := in.Open(name)
	if err != nil {
		return "", err
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "", err
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Digest tells two states of a mock-up apart by the names and contents of its files. It is
// empty if the workspace has no such mock-up.
func Digest(root, name string) (string, error) {
	in, err := open(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	defer in.Close()
	found, err := files(in, name)
	if err != nil || len(found) == 0 {
		return "", err
	}
	sum := sha256.New()
	for _, at := range slices.Sorted(maps.Keys(found)) {
		// The name of the mock-up itself does not count, so that a copy with another name
		// has the same digest.
		fmt.Fprintf(sum, "%q %s\n", at[len(name):], found[at].sum)
	}
	return hex.EncodeToString(sum.Sum(nil)), nil
}

// Copy makes the mock-up to in the workspace toRoot the same as the mock-up from in fromRoot,
// and removes it if that is missing. Files that are the same already stay as they are.
func Copy(fromRoot, from, toRoot, to string) error {
	if err := copyMockup(fromRoot, from, toRoot, to); err != nil {
		return fmt.Errorf("copy the mock-up %s: %w", from, err)
	}
	return nil
}

func copyMockup(fromRoot, from, toRoot, to string) error {
	wanted := map[string]file{}
	source, err := open(fromRoot, from)
	switch {
	case err == nil:
		defer source.Close()
		if wanted, err = files(source, from); err != nil {
			return err
		}
	case !errors.Is(err, fs.ErrNotExist):
		return err
	}
	if len(wanted) == 0 {
		return Remove(toRoot, to)
	}
	if !Contains(toRoot, Dir+"/"+to) {
		return ErrElsewhere
	}
	if err := os.MkdirAll(filepath.Join(toRoot, filepath.FromSlash(Dir)), 0o755); err != nil {
		return err
	}
	if err := KeepOutOfCommits(toRoot); err != nil {
		return err
	}
	target, err := open(toRoot, to)
	if err != nil {
		return err
	}
	defer target.Close()
	have, err := files(target, to)
	if err != nil {
		return err
	}
	for at := range have {
		if _, stays := wanted[from+at[len(to):]]; !stays {
			if err := target.RemoveAll(at); err != nil {
				return err
			}
		}
	}
	for _, at := range slices.Sorted(maps.Keys(wanted)) {
		name := to + at[len(from):]
		if have[name].sum == wanted[at].sum {
			continue
		}
		if err := copyFile(source, at, target, name, wanted[at].info); err != nil {
			return err
		}
	}
	return nil
}

// copyFile writes a file beside the old one and then takes its place, so that nobody sees half
// a file. The copy has the time of the original.
func copyFile(from *os.Root, name string, to *os.Root, as string, info fs.FileInfo) error {
	if dir := path.Dir(as); dir != "." {
		if err := to.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	source, err := from.Open(name)
	if err != nil {
		return err
	}
	defer source.Close()
	part := as + ".muxon-part"
	out, err := to.OpenFile(part, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o644)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, source)
	err = errors.Join(err, out.Close())
	if err == nil {
		err = to.Chtimes(part, info.ModTime(), info.ModTime())
	}
	if err == nil {
		err = to.Rename(part, as)
	}
	if err != nil {
		return errors.Join(err, to.Remove(part))
	}
	return nil
}

// Remove deletes a mock-up of a workspace. One that is missing is fine.
func Remove(root, name string) error {
	in, err := open(root, name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer in.Close()
	return in.RemoveAll(name)
}

// Page returns the page that a mock-up starts with, relative to the workspace and with
// slashes, or "" if it has none.
func Page(root, name string) string {
	in, err := open(root, name)
	if err != nil {
		return ""
	}
	defer in.Close()
	found, err := files(in, name)
	if err != nil {
		return ""
	}
	if _, ok := found[name+"/index.html"]; ok {
		return Dir + "/" + name + "/index.html"
	}
	for _, at := range slices.Sorted(maps.Keys(found)) {
		if ext := path.Ext(at); ext == ".html" || ext == ".htm" {
			return Dir + "/" + at
		}
	}
	return ""
}
