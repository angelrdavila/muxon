// Package files reads the folders and files of a project for a person to look at. It
// changes nothing and starts no program, so it is safe in a folder that nobody trusts.
package files

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

const (
	// maxSize is the size of the largest file that is read.
	maxSize = 10 << 20
	// maxEntries is how many entries of one folder are listed.
	maxEntries = 5000
	// batch is how many entries are read from a folder at a time.
	batch = 1000

	// links are the kinds of entries that may be links. Windows has links between folders
	// that Go calls irregular.
	links = fs.ModeSymlink | fs.ModeIrregular
	// special are the kinds that hold no text, and that can wait forever when opened.
	special = fs.ModeDevice | fs.ModeCharDevice | fs.ModeNamedPipe | fs.ModeSocket
)

// The reasons why something in a project is not shown, next to those of [fs].
var (
	ErrBinary   = errors.New("the file is not text")
	ErrTooLarge = errors.New("the file is too large to show")
	ErrFolder   = errors.New("the path is a folder")
	ErrSpecial  = errors.New("the path is neither a file nor a folder")
	ErrOutside  = errors.New("the link leads out of the project")
	ErrBroken   = errors.New("the link leads nowhere")
	ErrLoop     = errors.New("the link leads to a folder around it")
)

// Project is the folder whose content is shown. Paths in it are relative and have
// slashes on every system. The folder itself is ".".
type Project struct{ root string }

// In returns the project in a folder.
func In(root string) Project { return Project{root: root} }

// Folder is what is in a folder.
type Folder struct {
	Path string
	// Entries are sorted for a person, folders first.
	Entries []Entry
	// Left is how many more entries there are.
	Left int
	// Err says why entries may be missing.
	Err error
}

// Entry is a file, a folder or a link in a folder.
type Entry struct {
	Name, Path string
	// Folder is set for a folder, and for a link to one, that can be opened.
	Folder bool
	// Ignored is set for what muxon leaves out of its searches, such as everything that
	// git ignores.
	Ignored bool
	// Link is what is written in a link. It is empty for everything else.
	Link string
	// Blocked is why a link is not followed: [ErrOutside], [ErrBroken] or [ErrLoop].
	Blocked error
}

// Folders reads folders. It stops early when ctx ends.
func (p Project) Folders(ctx context.Context, paths []string) []Folder {
	var rules *security.IgnoreRules
	if p.plainRules(".") {
		loaded, err := security.LoadIgnore(p.root, nil)
		if err != nil {
			slog.Warn("read the ignore rules of a project", "err", err)
		}
		rules = loaded
	}
	var found []Folder
	for _, folder := range paths {
		if ctx.Err() != nil {
			break
		}
		found = append(found, p.folder(ctx, folder, rules))
	}
	return found
}

func (p Project) folder(ctx context.Context, folder string, rules *security.IgnoreRules) Folder {
	found := Folder{Path: folder}
	listed, err := p.list(ctx, folder)
	found.Err = err
	around := p.around(folder)
	for _, item := range listed {
		if ctx.Err() != nil {
			break
		}
		found.Entries = append(found.Entries, p.entry(folder, item, around))
	}
	slices.SortFunc(found.Entries, compareEntries)
	if len(found.Entries) > maxEntries {
		found.Left = len(found.Entries) - maxEntries
		found.Entries = slices.Clone(found.Entries[:maxEntries])
	}
	if !p.plainRules(folder) {
		rules = nil
	}
	within := ignoredFolder(rules, folder)
	for i := range found.Entries {
		entry := &found.Entries[i]
		entry.Ignored = within || rules.SkipInSearchList(entry.Path) || entry.Folder && entry.Link == "" && rules.SkipDir(entry.Path)
	}
	return found
}

// list returns the entries of a folder in the order of the system.
func (p Project) list(ctx context.Context, folder string) ([]fs.DirEntry, error) {
	file, _, err := p.open(folder)
	if err != nil {
		return nil, err
	}
	defer file.Close()
	var found []fs.DirEntry
	for ctx.Err() == nil {
		more, err := file.ReadDir(batch)
		found = append(found, more...)
		if errors.Is(err, io.EOF) {
			return found, nil
		}
		if err != nil {
			return found, err
		}
	}
	return found, ctx.Err()
}

// around returns the folders from the project down to folder, to find links that lead
// back to one of them.
func (p Project) around(folder string) []fs.FileInfo {
	var found []fs.FileInfo
	for ; ; folder = path.Dir(folder) {
		if info, err := os.Stat(p.full(folder)); err == nil {
			found = append(found, info)
		}
		if folder == "." {
			return found
		}
	}
}

func (p Project) entry(folder string, item fs.DirEntry, around []fs.FileInfo) Entry {
	entry := Entry{Name: item.Name(), Path: path.Join(folder, item.Name()), Folder: item.IsDir()}
	if item.Type()&links == 0 {
		return entry
	}
	link, err := os.Readlink(p.full(entry.Path))
	if err != nil {
		return entry
	}
	entry.Link = link
	real, err := p.resolve(entry.Path)
	if err != nil {
		entry.Blocked = ErrBroken
		if errors.Is(err, ErrOutside) {
			entry.Blocked = ErrOutside
		}
		return entry
	}
	info, err := os.Stat(p.full(real))
	switch {
	case err != nil:
		entry.Blocked = ErrBroken
	case info.IsDir() && slices.ContainsFunc(around, func(other fs.FileInfo) bool { return os.SameFile(info, other) }):
		entry.Blocked = ErrLoop
	default:
		entry.Folder = info.IsDir()
	}
	return entry
}

// full returns the path that the system knows.
func (p Project) full(name string) string { return filepath.Join(p.root, filepath.FromSlash(name)) }

// resolve follows the links in a path. The result is relative to the project and has none.
func (p Project) resolve(name string) (string, error) {
	full, err := filepath.EvalSymlinks(p.full(name))
	if err != nil {
		if info, linkErr := os.Lstat(p.full(name)); linkErr == nil && info.Mode()&links != 0 && !errors.Is(err, fs.ErrPermission) {
			return "", fmt.Errorf("%w: %w", ErrBroken, err)
		}
		return "", err
	}
	top, err := os.Stat(p.root)
	if err != nil {
		return "", err
	}
	real := "."
	for folder := full; ; folder = filepath.Dir(folder) {
		if info, err := os.Stat(folder); err == nil && os.SameFile(info, top) {
			return filepath.ToSlash(real), nil
		}
		if folder == filepath.Dir(folder) {
			return "", ErrOutside
		}
		real = filepath.Join(filepath.Base(folder), real)
	}
}

// open opens a file or a folder of the project. [os.Root] refuses a link that was
// changed after resolve followed it.
func (p Project) open(name string) (*os.File, fs.FileInfo, error) {
	real, err := p.resolve(name)
	if err != nil {
		return nil, nil, err
	}
	root, err := os.OpenRoot(p.root)
	if err != nil {
		return nil, nil, err
	}
	defer root.Close()
	info, err := root.Stat(filepath.FromSlash(real))
	if err != nil {
		return nil, nil, err
	}
	if info.Mode()&special != 0 {
		return nil, nil, ErrSpecial
	}
	file, err := root.Open(filepath.FromSlash(real))
	return file, info, err
}

// plainRules reports whether the ignore rules for a folder can be read without waiting.
// One of the files could be a pipe.
func (p Project) plainRules(folder string) bool {
	for ; ; folder = path.Dir(folder) {
		for _, name := range []string{".gitignore", ".muxonignore"} {
			info, err := os.Stat(p.full(path.Join(folder, name)))
			if err == nil && info.Mode()&special != 0 {
				return false
			}
		}
		if folder == "." {
			return true
		}
	}
}

// ignoredFolder reports whether a folder or one around it is ignored. git does not look
// for exceptions inside such a folder.
func ignoredFolder(rules *security.IgnoreRules, folder string) bool {
	for ; folder != "."; folder = path.Dir(folder) {
		if rules.SkipDir(folder) {
			return true
		}
	}
	return false
}

func compareEntries(a, b Entry) int {
	if a.Folder != b.Folder {
		if a.Folder {
			return -1
		}
		return 1
	}
	return compareNames(a.Name, b.Name)
}

// compareNames sorts the way a person does: "file2" comes before "File10".
func compareNames(a, b string) int {
	restA, restB := a, b
	for restA != "" && restB != "" {
		numberA, numberB := leadingDigits(restA), leadingDigits(restB)
		if numberA != "" && numberB != "" {
			if order := compareNumbers(numberA, numberB); order != 0 {
				return order
			}
			restA, restB = restA[len(numberA):], restB[len(numberB):]
			continue
		}
		charA, sizeA := utf8.DecodeRuneInString(restA)
		charB, sizeB := utf8.DecodeRuneInString(restB)
		if charA, charB = unicode.ToLower(charA), unicode.ToLower(charB); charA != charB {
			return int(charA) - int(charB)
		}
		restA, restB = restA[sizeA:], restB[sizeB:]
	}
	if len(restA) != len(restB) {
		return len(restA) - len(restB)
	}
	return strings.Compare(a, b)
}

func leadingDigits(text string) string {
	return text[:len(text)-len(strings.TrimLeft(text, "0123456789"))]
}

// compareNumbers compares digits of any length.
func compareNumbers(a, b string) int {
	a, b = strings.TrimLeft(a, "0"), strings.TrimLeft(b, "0")
	if len(a) != len(b) {
		return len(a) - len(b)
	}
	return strings.Compare(a, b)
}
