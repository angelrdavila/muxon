package index

import (
	"cmp"
	"fmt"
	"path"
	"slices"
	"strings"
)

// folder is a folder of the map. One that holds nothing but another folder is joined with it.
type folder struct {
	path    string
	files   []string
	folders []*folder
	// total counts the files at any depth, and rank adds up their ranks.
	total int
	rank  float64

	// open folders show what is in them, in lines of their own. named ones list their files.
	open  bool
	named bool
}

func newTree(files []*mapFile) *folder {
	root := &folder{}
	folders := map[string]*folder{".": root}
	var find func(dir string) *folder
	find = func(dir string) *folder {
		if d := folders[dir]; d != nil {
			return d
		}
		d := &folder{path: dir + "/"}
		folders[dir] = d
		parent := find(path.Dir(dir))
		parent.folders = append(parent.folders, d)
		return d
	}
	for _, f := range files {
		d := find(path.Dir(f.path))
		d.files = append(d.files, path.Base(f.path))
		d.rank += f.rank
	}
	root.finish()
	return root
}

// finish adds up the counts, joins folders and sorts everything by name.
func (d *folder) finish() {
	slices.Sort(d.files)
	d.total = len(d.files)
	for i, sub := range d.folders {
		sub.finish()
		d.total += sub.total
		d.rank += sub.rank
		if len(sub.files) == 0 && len(sub.folders) == 1 {
			d.folders[i] = sub.folders[0]
		}
	}
	slices.SortFunc(d.folders, func(a, b *folder) int { return cmp.Compare(a.path, b.path) })
}

// outline returns the folders in at most room bytes. It starts with the top level, opens
// folders level by level as long as they fit, and then names the files where there is room
// left. In each step the folders with the most relevant files come first.
func (d *folder) outline(room int) string {
	d.close()
	d.open = true
	if len(d.text()) > room {
		return d.topOnly(room)
	}
	room -= len(d.text())
	byRank := func(a, b *folder) int {
		return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(a.path, b.path))
	}
	shown := []*folder{d}
	for level := slices.SortedFunc(slices.Values(d.folders), byRank); len(level) > 0; {
		var next []*folder
		for _, f := range level {
			shown = append(shown, f)
			if len(f.folders) == 0 {
				continue
			}
			before := len(f.text())
			f.open = true
			if more := len(f.text()) - before; more <= room {
				room -= more
				next = append(next, f.folders...)
			} else {
				f.open = false
			}
		}
		slices.SortFunc(next, byRank)
		level = next
	}
	slices.SortFunc(shown, byRank)
	for _, f := range shown {
		if len(f.files) == 0 || !f.open && len(f.folders) > 0 {
			continue
		}
		before := len(f.line())
		f.named = true
		if more := len(f.line()) - before; more <= room {
			room -= more
		} else {
			f.named = false
		}
	}
	return d.text()
}

// topOnly returns as many folders of the top level as fit, and a count of the others.
func (d *folder) topOnly(room int) string {
	const restBytes = 60
	room -= restBytes
	kept, left, leftFiles := []*folder{}, 0, len(d.files)
	for _, f := range slices.SortedFunc(slices.Values(d.folders), func(a, b *folder) int {
		return cmp.Or(cmp.Compare(b.rank, a.rank), cmp.Compare(a.path, b.path))
	}) {
		if n := len(f.line()); n <= room {
			room -= n
			kept = append(kept, f)
			continue
		}
		left++
		leftFiles += f.total
	}
	if len(kept) == 0 {
		return ""
	}
	slices.SortFunc(kept, func(a, b *folder) int { return cmp.Compare(a.path, b.path) })
	var b strings.Builder
	for _, f := range kept {
		b.WriteString(f.line())
	}
	fmt.Fprintf(&b, "and %d more folders, %d more files\n", left, leftFiles)
	return b.String()
}

func (d *folder) close() {
	d.open, d.named = false, false
	for _, f := range d.folders {
		f.close()
	}
}

func (d *folder) text() string {
	var b strings.Builder
	d.write(&b)
	return b.String()
}

func (d *folder) write(b *strings.Builder) {
	if !d.open || len(d.files) > 0 {
		b.WriteString(d.line())
	}
	if d.open {
		for _, f := range d.folders {
			f.write(b)
		}
	}
}

func (d *folder) line() string {
	name := cmp.Or(d.path, "./")
	switch {
	case d.named:
		return name + ": " + strings.Join(d.files, " ") + "\n"
	case !d.open && len(d.folders) > 0:
		return fmt.Sprintf("%s %d with subfolders\n", name, d.total)
	default:
		return fmt.Sprintf("%s %d\n", name, len(d.files))
	}
}
