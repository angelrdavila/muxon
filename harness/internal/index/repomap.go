// Package index builds the repo map: the names a project defines and where.
package index

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/atomicfile"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

const (
	stateDir = ".muxon"

	// mapVersion changes when the same files would give a different map, or the cache
	// has another format.
	mapVersion = 4

	maxFileBytes = 1 << 20
	sniffBytes   = 8000
)

// Symbol is one name defined in a file. A text file in which no names were found
// has one Symbol without Name and Line.
type Symbol struct {
	Path string `json:"-"`
	Name string `json:"name,omitempty"`
	Line int    `json:"line,omitempty"`
}

// RepoMap is the cache on disk. Files has every file that could be read, by its path from
// the root with slashes.
type RepoMap struct {
	Version     int                   `json:"version"`
	GeneratedAt time.Time             `json:"generated_at"`
	Files       map[string]cachedFile `json:"files"`
}

// cachedFile has what was found in a file and how it looked just before it was read. A
// binary file has no symbols.
type cachedFile struct {
	// Modified is in nanoseconds since 1970.
	Modified int64    `json:"modified"`
	Size     int64    `json:"size"`
	Symbols  []Symbol `json:"symbols,omitempty"`
	// References are the names that the file uses.
	References references `json:"references,omitempty"`
}

// CachePath returns the workspace cache file path.
func CachePath(workspaceRoot string) string {
	return filepath.Join(workspaceRoot, stateDir, "index", "repomap.json")
}

// LoadOrBuild is [Build], but reads only files that are new or changed since the cache was
// written. It works without a usable cache, and when the cache can't be written.
func LoadOrBuild(workspaceRoot, goal string, ign *security.IgnoreRules, pol *security.Policy) (*Map, error) {
	cache := CachePath(workspaceRoot)
	files, err := listFiles(workspaceRoot, ign, pol)
	if err != nil {
		return nil, err
	}
	entries, changed := readFiles(files, loadCache(cache))
	if changed {
		_ = saveCache(cache, entries) // Without a cache the next call is only slower.
	}
	return newMap(files, entries, goal), nil
}

// Build returns the map of every text file in the workspace, ranked for goal.
func Build(workspaceRoot, goal string, ign *security.IgnoreRules, pol *security.Policy) (*Map, error) {
	files, err := listFiles(workspaceRoot, ign, pol)
	if err != nil {
		return nil, err
	}
	entries, _ := readFiles(files, nil)
	return newMap(files, entries, goal), nil
}

type sourceFile struct {
	abs, rel string
	modified int64
	size     int64
}

// listFiles returns the files that search would look at. Hidden ones are left
// out, and with them muxon's own state, which holds a copy of every file it edits.
func listFiles(root string, ign *security.IgnoreRules, pol *security.Policy) ([]sourceFile, error) {
	var files []sourceFile
	err := filepath.WalkDir(root, func(abs string, d os.DirEntry, err error) error {
		if err != nil || abs == root {
			return nil
		}
		rel, err := filepath.Rel(root, abs)
		if err != nil {
			return nil
		}
		rel = filepath.ToSlash(rel)
		hidden := strings.HasPrefix(d.Name(), ".")
		if d.IsDir() {
			if hidden || ign.SkipDir(rel) {
				return filepath.SkipDir
			}
			return nil
		}
		if hidden || !d.Type().IsRegular() || ign.SkipInSearchList(rel) || pol != nil && pol.DenyRead(rel) {
			return nil
		}
		info, err := d.Info()
		if err != nil || info.Size() > maxFileBytes {
			return nil
		}
		files = append(files, sourceFile{abs: abs, rel: rel, modified: info.ModTime().UnixNano(), size: info.Size()})
		return nil
	})
	return files, err
}

// readFiles returns the entries for the next cache, without files that can't be read. It
// takes unchanged files from cached and reads the others on every processor. changed is set
// when entries differ from cached.
func readFiles(files []sourceFile, cached map[string]cachedFile) (entries map[string]cachedFile, changed bool) {
	entries = make(map[string]cachedFile, len(files))
	var stale []sourceFile
	for _, f := range files {
		entry, ok := cached[f.rel]
		if !ok || entry.Modified != f.modified || entry.Size != f.size {
			stale = append(stale, f)
			continue
		}
		entries[f.rel] = entry
	}
	changed = len(entries) != len(cached)

	read := make([]cachedFile, len(stale))
	failed := make([]bool, len(stale))
	onEveryProcessor(len(stale), func(i int) {
		entry, err := readFile(stale[i])
		read[i], failed[i] = entry, err != nil
	})
	for i, f := range stale {
		if !failed[i] {
			entries[f.rel] = read[i]
			changed = true
		}
	}
	return entries, changed
}

// onEveryProcessor calls work with every number below n, several at a time.
func onEveryProcessor(n int, work func(i int)) {
	var next atomic.Int64
	var wg sync.WaitGroup
	for range min(runtime.GOMAXPROCS(0), n) {
		wg.Go(func() {
			for i := int(next.Add(1)) - 1; i < n; i = int(next.Add(1)) - 1 {
				work(i)
			}
		})
	}
	wg.Wait()
}

func readFile(f sourceFile) (cachedFile, error) {
	entry := cachedFile{Modified: f.modified, Size: f.size}
	b, err := os.ReadFile(f.abs)
	if err != nil {
		return entry, err
	}
	if bytes.IndexByte(b[:min(len(b), sniffBytes)], 0) >= 0 {
		return entry, nil
	}
	content := string(b)
	entry.Symbols = extractSymbols(f.rel, content)
	if len(entry.Symbols) == 0 {
		entry.Symbols = []Symbol{{Path: f.rel}}
	}
	entry.References = extractReferences(f.rel, content)
	return entry, nil
}

// loadCache returns the files of the cache, or none if it is missing, damaged or from
// another version.
func loadCache(cache string) map[string]cachedFile {
	b, err := os.ReadFile(cache) //nolint:gosec // G304: muxon's own cache file in the workspace
	if err != nil {
		return nil
	}
	var m RepoMap
	if err := json.Unmarshal(b, &m); err != nil || m.Version != mapVersion {
		return nil
	}
	for rel, entry := range m.Files {
		for i := range entry.Symbols {
			entry.Symbols[i].Path = rel
		}
	}
	return m.Files
}

func saveCache(cache string, entries map[string]cachedFile) error {
	if err := os.MkdirAll(filepath.Dir(cache), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(RepoMap{Version: mapVersion, GeneratedAt: time.Now().UTC(), Files: entries})
	if err != nil {
		return err
	}
	return atomicfile.Write(cache, b, 0o644)
}
