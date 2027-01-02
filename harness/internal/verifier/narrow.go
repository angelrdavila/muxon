package verifier

import (
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

const (
	// FilterPlaceholder stands for one test in a filter command.
	FilterPlaceholder = "{filter}"
	// BasePlaceholder stands for the commit that changes are compared with.
	BasePlaceholder = "{base}"
	// FilesPlaceholder stands for the changed files.
	FilesPlaceholder = "{files}"
)

// FilterArgv returns the command that runs the tests that filter names. The filter stays
// one argument and can't be a flag.
func FilterArgv(command, filter string) ([]string, error) {
	switch {
	case !strings.Contains(command, FilterPlaceholder):
		return nil, errors.New("filter_command is not configured")
	case strings.TrimSpace(filter) == "":
		return nil, errors.New("filter is required")
	case strings.ContainsAny(filter, " \t\r\n"):
		return nil, errors.New("filter must be one token")
	case strings.HasPrefix(filter, "-"):
		return nil, errors.New("filter must not start with a dash")
	}
	argv := SplitCommand(command)
	for i, arg := range argv {
		argv[i] = strings.ReplaceAll(arg, FilterPlaceholder, filter)
	}
	return argv, nil
}

// ChangeSet is what the command for affected tests is told about a change.
type ChangeSet struct {
	// Base is the commit before the change. It is empty when there is none.
	Base string
	// Files are paths from the workspace root, with slashes, of files that exist.
	Files []string
	// Deleted reports that files are gone, which Files can't name.
	Deleted bool
	// Incomplete reports that Files may lack some.
	Incomplete bool
}

// AffectedArgv fills in the placeholders of a command that runs the tests that a change
// affects. An argument with [FilesPlaceholder] is repeated for each file. The error says
// why the command could miss a test.
func AffectedArgv(command string, change ChangeSet) ([]string, error) {
	if strings.Contains(command, BasePlaceholder) && change.Base == "" {
		return nil, errors.New("there is no commit to compare the change with")
	}
	if strings.Contains(command, FilesPlaceholder) {
		switch {
		case change.Incomplete:
			return nil, errors.New("muxon does not know every file that changed")
		case change.Deleted:
			return nil, errors.New("the change deleted files, which " + FilesPlaceholder + " can't name")
		case len(change.Files) == 0:
			return nil, errors.New("no changed file was found")
		}
	}
	var argv []string
	size := 0
	for _, arg := range SplitCommand(command) {
		arg = strings.ReplaceAll(arg, BasePlaceholder, change.Base)
		if !strings.Contains(arg, FilesPlaceholder) {
			argv = append(argv, arg)
			size += len(arg) + 1
			continue
		}
		for _, file := range change.Files {
			if strings.HasPrefix(file, "-") {
				file = "./" + file
			}
			one := strings.ReplaceAll(arg, FilesPlaceholder, file)
			argv = append(argv, one)
			size += len(one) + 1
		}
	}
	if size > maxCommandLine() {
		return nil, fmt.Errorf("%d changed files are too many for one command", len(change.Files))
	}
	return argv, nil
}

// maxCommandLine is a length that every program can be started with. On Windows, those
// that are scripts get theirs through cmd.exe, which takes 8191 characters.
func maxCommandLine() int {
	if runtime.GOOS == "windows" {
		return 8000
	}
	return 100_000
}

// Names reports whether one of the picks, such as a path or the name of a test, covers the
// test file rel. The name of a test counts when content has it.
func Names(picks []string, rel string, content []byte) bool {
	rel = cleanGamingPath(rel)
	base := path.Base(rel)
	stem := strings.TrimSuffix(base, path.Ext(base))
	return slices.ContainsFunc(picks, func(pick string) bool {
		pick = path.Clean(strings.TrimSuffix(filepath.ToSlash(pick), "/..."))
		if pick == "." || strings.Contains(pick, stem) || strings.HasPrefix(rel, pick+"/") {
			return true
		}
		if strings.Contains(pick, "/") {
			return false
		}
		return slices.ContainsFunc(word.FindAllString(pick, -1), func(name string) bool {
			return slices.Contains(word.FindAllString(string(content), -1), name)
		})
	})
}

var word = regexp.MustCompile(`[\pL\pN_]+`)

// CommandPicks returns the arguments of a command that can name tests.
func CommandPicks(argv []string) []string {
	var picks []string
	for i, arg := range argv {
		if i == 0 {
			continue
		}
		if strings.HasPrefix(arg, "-") {
			_, value, ok := strings.Cut(arg, "=")
			if !ok {
				continue
			}
			arg = value
		}
		// A short word, such as "test" or "run", is more likely a part of the tool.
		if len(arg) > 4 || strings.ContainsAny(arg, `/\.`) {
			picks = append(picks, arg)
		}
	}
	return picks
}
