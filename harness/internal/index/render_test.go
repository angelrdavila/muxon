package index

import (
	"fmt"
	"strings"
	"testing"
)

// largeRepo has 1200 files in 12 folders at the top, in a language nobody knows.
func largeRepo() map[string]string {
	files := map[string]string{"README.md": "# Zorp\n", "build.zorp": "proc buildAll(a) {\n}\n"}
	for i := range 1200 {
		dir := fmt.Sprintf("part%02d/src/area%d", i%12, i%7)
		files[fmt.Sprintf("%s/file%04d.zorp", dir, i)] = fmt.Sprintf(
			"proc orderStep%d(a) {\n  orderStep%d(a)\n}\nproc helpWith%d(a) {\n  buildAll(a)\n}\n", i, i/3, i)
	}
	return files
}

func build(t *testing.T, files map[string]string, goal string) *Map {
	t.Helper()
	m, err := Build(writeFiles(t, files), goal, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	return m
}

func TestMapKeepsToItsSizeInWholeLines(t *testing.T) {
	t.Parallel()
	m := build(t, largeRepo(), "fix orderStep77")
	known := map[string]bool{}
	for _, f := range m.files {
		known[f.path] = true
	}
	for size := 0; size < 20_000; size = size*5/4 + 1 {
		text := m.Render(size)
		if len(text) > size {
			t.Errorf("map for %d bytes has %d", size, len(text))
		}
		if text == "" {
			if size > 400 {
				t.Errorf("no map for %d bytes", size)
			}
			continue
		}
		if !strings.HasSuffix(text, "\n") {
			t.Errorf("map for %d bytes ends in the middle of a line", size)
		}
		_, files, _ := strings.Cut(text, symbolsTitle)
		for line := range strings.Lines(files) {
			path, symbols, ok := strings.Cut(line, ": ")
			if strings.HasPrefix(line, "Not everything fits") {
				continue
			}
			if !ok || !known[path] || strings.TrimSpace(symbols) == "" {
				t.Errorf("map for %d bytes has the line %q", size, line)
			}
		}
	}
}

func TestLargeMapHasOutlineAndBestFiles(t *testing.T) {
	t.Parallel()
	text := build(t, largeRepo(), "fix orderStep77").Render(4000)
	outline, files, _ := strings.Cut(text, symbolsTitle)
	for i := range 12 {
		if folder := fmt.Sprintf("\npart%02d/src/", i); !strings.Contains(outline, folder) {
			t.Errorf("the outline misses %s", folder)
		}
	}
	if !strings.Contains(files, "\npart05/src/area0/file0077.zorp: orderStep77:1 helpWith77:4\n") {
		t.Errorf("the files miss the one in the goal:\n%s", files)
	}
	if !strings.Contains(files, "of 1202 files have a line above") || !strings.Contains(files, "repo-map") {
		t.Errorf("the end does not say what is missing: %q", files[max(len(files)-200, 0):])
	}
	if len(text) < 3500 {
		t.Errorf("map has %d bytes, want most of the 4000", len(text))
	}
}

func TestSmallRepoGetsTheWholeMap(t *testing.T) {
	t.Parallel()
	m := build(t, map[string]string{"a.zorp": "proc one(a) {\n}\nproc two(a) {\n}\n", "b/c.txt": "text\n"}, "")
	const want = "a.zorp: one:1 two:3\nb/c.txt\n"
	if got := m.Render(len(want)); got != want {
		t.Errorf("map = %q, want %q", got, want)
	}
	if got := m.Render(len(want) - 1); len(got) >= len(want) {
		t.Errorf("map = %q, want less", got)
	}
}

func TestTooManyFoldersAreCounted(t *testing.T) {
	t.Parallel()
	files := map[string]string{}
	for i := range 300 {
		files[fmt.Sprintf("package%03d/main.zorp", i)] = fmt.Sprintf("proc start%dNow(a) {\n}\n", i)
	}
	text := build(t, files, "").Render(2000)
	if !strings.Contains(text, "more folders, ") || !strings.Contains(text, "package000/") {
		t.Errorf("map = %q, want some folders and a count of the others", text)
	}
}

func TestManySymbolsInFewFiles(t *testing.T) {
	t.Parallel()
	var big strings.Builder
	for i := range 500 {
		fmt.Fprintf(&big, "proc doThing%d(a) {\n}\n", i)
	}
	m := build(t, map[string]string{"src/big.zorp": big.String(), "src/use.zorp": "proc useIt(a) {\n  doThing499(a)\n}\n"}, "")
	text := m.Render(3000)
	if len(text) < 2700 || !strings.Contains(text, " doThing499:999 ") || !strings.Contains(text, " more\n") {
		t.Errorf("map of %d bytes = %q, want the space used, the symbol in use and a count", len(text), text)
	}
	if got := m.Under("src/use.zorp").Render(3000); got != "src/use.zorp: useIt:1\n" {
		t.Errorf("map of one file = %q", got)
	}
}

func TestMapUnderAPath(t *testing.T) {
	t.Parallel()
	m := build(t, map[string]string{"a/b/c.zorp": "proc one(a) {\n}\n", "ab/d.zorp": "proc two(a) {\n}\n"}, "")
	for path, want := range map[string]int{"": 2, ".": 2, "a": 1, "./a/": 1, `a\b`: 1, "a/b/c.zorp": 1, "ab": 1, "b": 0} {
		if got := len(m.Under(path).files); got != want {
			t.Errorf("Under(%q) has %d files, want %d", path, got, want)
		}
	}
	if !m.Under("b").Empty() || m.Empty() {
		t.Error("Empty() is wrong")
	}
}
