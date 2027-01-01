package testutil

import (
	"bytes"
	"flag"
	"os"
	"path/filepath"
	"strings"
)

// shortenTestLog makes go test faster. The testing package logs every file and variable
// that the tests look at, and go test checks each line of that log before it takes a result
// from the cache and when it saves one. Tests that start sessions log more than 100,000
// lines. Most are repeated or about temporary files, which go test checks only to leave
// them out, as it does with everything outside the module. Call it after the tests ran.
func shortenTestLog() error {
	given := flag.Lookup("test.testlogfile")
	if given == nil || given.Value.String() == "" {
		return nil
	}
	path := given.Value.String()
	log, err := os.ReadFile(path) //nolint:gosec // G304: go test chose the path
	if err != nil {
		return err
	}
	return os.WriteFile(path, shorterLog(log, temporaryFolders()), 0o600) //nolint:gosec // G703: as above
}

// temporaryFolders returns the folder of temporary files, by each name that it has. It
// returns none if the folder is in the module, whose files count.
func temporaryFolders() []string {
	folders := []string{filepath.Clean(os.TempDir())}
	if real, err := filepath.EvalSymlinks(folders[0]); err == nil && real != folders[0] {
		folders = append(folders, real)
	}
	here, err := os.Getwd()
	if err != nil {
		return nil
	}
	for _, folder := range folders {
		for dir := here; ; dir = filepath.Dir(dir) {
			if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
				if within(folder, dir) {
					return nil
				}
				break
			}
			if dir == filepath.Dir(dir) {
				return nil
			}
		}
	}
	return folders
}

func within(path, folder string) bool {
	return path == folder || strings.HasPrefix(path, strings.TrimSuffix(folder, string(filepath.Separator))+string(filepath.Separator))
}

// shorterLog leaves out the files in the temporary folders, and lines that are there
// already. A relative path stays, because its meaning changes when a test changes the folder.
func shorterLog(log []byte, temporary []string) []byte {
	var short bytes.Buffer
	seen := map[string]bool{}
	for line := range strings.Lines(string(log)) {
		what, name, _ := strings.Cut(strings.TrimSuffix(line, "\n"), " ")
		file := what == "open" || what == "stat"
		if file && filepath.IsAbs(name) || what == "getenv" {
			if seen[line] {
				continue
			}
			seen[line] = true
		}
		if file && filepath.IsAbs(name) && inAny(filepath.Clean(name), temporary) {
			continue
		}
		short.WriteString(line)
	}
	return short.Bytes()
}

func inAny(path string, folders []string) bool {
	for _, folder := range folders {
		if within(path, folder) {
			return true
		}
	}
	return false
}
