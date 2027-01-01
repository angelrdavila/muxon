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

	"github.com/angelrdavila/muxon/harness/internal/security"
)

const (
	// maxSize is the size of the largest file that is read.
	maxSize = 10 << 20
	// maxEntries is how many entries of one folder are listed.
	maxEntries = 5000
	// batch is how many entries are read from a folder at a time.
	batch = 1000
	// maxRules is the size of the largest file with ignore rules that is used. Every rule
	// takes far more memory than its text.
	maxRules = 128 << 10
	// maxHops is how many links in a row are followed.
	maxHops = 100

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
	// Blocked is why a link is not followed: [ErrOutside], [ErrBroken] or [ErrLoop]. What
	// a link outside the project leads to is not looked at, because that could wait for a
	// network or tell another computer about the user.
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
	for _, name := range paths {
		if folder := p.folder(ctx, name, rules); ctx.Err() == nil {
			found = append(found, folder)
		}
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
			return found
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
	within := insideIgnored(rules, folder)
	for i := range found.Entries {
		if ctx.Err() != nil {
			return found
		}
		entry := &found.Entries[i]
		entry.Ignored = within || rules.SkipInSearchList(entry.Path) ||
			entry.Folder && entry.Link == "" && rules.SkipDir(entry.Path) && p.onlyIgnored(ctx, entry.Path, rules)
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
		if info, err := p.stat(folder); err == nil {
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
	info, err := p.stat(entry.Path)
	switch {
	case errors.Is(err, ErrOutside):
		entry.Blocked = ErrOutside
	case errors.Is(err, fs.ErrPermission):
		return entry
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
// It goes step by step, so that it never touches anything outside.
func (p Project) resolve(name string) (string, error) {
	at, rest := ".", strings.Split(name, "/")
	own, hops := len(rest), 0
	for len(rest) > 0 {
		part, linked := rest[0], len(rest) > own
		rest = rest[1:]
		own = min(own, len(rest))
		if part == "" || part == "." {
			continue
		}
		if part == ".." {
			if at == "." {
				return "", ErrOutside
			}
			at = path.Dir(at)
			continue
		}
		next := path.Join(at, part)
		info, err := os.Lstat(p.full(next))
		if err != nil {
			if linked && !errors.Is(err, fs.ErrPermission) {
				err = fmt.Errorf("%w: %w", ErrBroken, err)
			}
			return "", err
		}
		target := ""
		if info.Mode()&links != 0 {
			target, _ = os.Readlink(p.full(next))
		}
		if target == "" {
			at = next
			continue
		}
		if hops++; hops > maxHops {
			return "", ErrBroken
		}
		if filepath.VolumeName(target) != "" || os.IsPathSeparator(target[0]) {
			inside, found := p.inside(target)
			if !found {
				return "", ErrOutside
			}
			at, target = ".", inside
		}
		rest = append(strings.Split(filepath.ToSlash(target), "/"), rest...)
	}
	return at, nil
}

// inside returns the part of a full path after the folder of the project. The path must
// name that folder as the project does, or without links.
func (p Project) inside(full string) (string, bool) {
	tops := []string{filepath.Clean(p.root)}
	if real, err := filepath.EvalSymlinks(p.root); err == nil {
		tops = append(tops, real)
	}
	for _, top := range tops {
		if len(full) < len(top) || !sameFolder(full[:len(top)], top) {
			continue
		}
		rest := full[len(top):]
		if rest == "" || os.IsPathSeparator(rest[0]) || os.IsPathSeparator(top[len(top)-1]) {
			return rest, true
		}
	}
	return "", false
}

// sameFolder compares two paths of folders that may differ in case, which the file system
// may ignore.
func sameFolder(a, b string) bool {
	if a == b || !strings.EqualFold(a, b) {
		return a == b
	}
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// stat describes what a path leads to.
func (p Project) stat(name string) (fs.FileInfo, error) {
	real, err := p.resolve(name)
	if err != nil {
		return nil, err
	}
	return os.Lstat(p.full(real))
}

// Stamp tells two states of a file apart. The zero value is a file that can't be read.
type Stamp struct{ size, modified int64 }

// Stamp returns the present state of a file.
func (p Project) Stamp(name string) Stamp {
	info, err := p.stat(name)
	if err != nil {
		return Stamp{}
	}
	return Stamp{size: info.Size(), modified: info.ModTime().UnixNano()}
}

// Spelled returns a path as [Project.Folders] lists it. A file system can accept other
// spellings, such as another case. What does not exist stays as it is.
func (p Project) Spelled(ctx context.Context, name string) string {
	at := "."
	for part := range strings.SplitSeq(path.Clean(name), "/") {
		at = path.Join(at, p.spelled(ctx, at, part))
	}
	return at
}

func (p Project) spelled(ctx context.Context, folder, name string) string {
	listed, err := p.list(ctx, folder)
	if err != nil || slices.ContainsFunc(listed, func(item fs.DirEntry) bool { return item.Name() == name }) {
		return name
	}
	real, err := p.resolve(folder)
	if err != nil {
		return name
	}
	wanted, err := os.Lstat(p.full(path.Join(real, name)))
	if err != nil {
		return name
	}
	for _, item := range listed {
		if ctx.Err() != nil {
			break
		}
		if info, err := os.Lstat(p.full(path.Join(real, item.Name()))); err == nil && os.SameFile(info, wanted) {
			return item.Name()
		}
	}
	return name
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

// plainRules reports whether the ignore rules for a folder can be read safely. One of the
// files could be a pipe, enormous, or a link out of the project.
func (p Project) plainRules(folder string) bool {
	for ; ; folder = path.Dir(folder) {
		for _, name := range []string{".gitignore", ".muxonignore"} {
			info, err := p.stat(path.Join(folder, name))
			if errors.Is(err, ErrOutside) || err == nil && (info.Mode()&special != 0 || info.Size() > maxRules) {
				return false
			}
		}
		if folder == "." {
			return true
		}
	}
}

// insideIgnored reports whether a folder or one around it is ignored by its own name. git
// does not look for exceptions inside such a folder.
func insideIgnored(rules *security.IgnoreRules, folder string) bool {
	for ; folder != "."; folder = path.Dir(folder) {
		if rules.SkipInSearchList(folder) {
			return true
		}
	}
	return false
}

// onlyIgnored reports whether everything in a folder is ignored. The rules do not tell
// "zorp/" from "zorp/*", which can have exceptions, so this looks at the first entries.
func (p Project) onlyIgnored(ctx context.Context, folder string, rules *security.IgnoreRules) bool {
	file, _, err := p.open(folder)
	if err != nil {
		return true
	}
	defer file.Close()
	listed, _ := file.ReadDir(batch)
	if !p.plainRules(folder) {
		return true
	}
	return !slices.ContainsFunc(listed, func(item fs.DirEntry) bool {
		name := path.Join(folder, item.Name())
		return ctx.Err() == nil && !rules.SkipInSearchList(name) && !(item.IsDir() && rules.SkipDir(name))
	})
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
