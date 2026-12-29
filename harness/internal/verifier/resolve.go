package verifier

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"unicode"
)

// ResolveOptions configures command resolution.
type ResolveOptions struct {
	CLIOverride string
	ConfigCmd   string
}

// ResolveCommand picks a default verify command for the workspace.
func ResolveCommand(workspaceRoot string) ([]string, bool) {
	return Resolve(workspaceRoot, ResolveOptions{})
}

// Resolve picks verify argv using spec precedence. Detection is a shortcut for
// common project files, not a list of what muxon supports: callers must carry on
// when nothing is detected.
func Resolve(workspaceRoot string, opt ResolveOptions) ([]string, bool) {
	if opt.CLIOverride != "" {
		return SplitCommand(opt.CLIOverride), true
	}
	if opt.ConfigCmd != "" {
		return SplitCommand(opt.ConfigCmd), true
	}
	pkg, hasPkg := readPackage(workspaceRoot)
	if hasPkg && pkg.hasTest() {
		return pkg.testCommand(workspaceRoot), true
	}
	if cmd := makeTest(workspaceRoot); cmd != nil {
		return cmd, true
	}
	if hasPytest(workspaceRoot) {
		return []string{"pytest", "-q"}, true
	}
	if hasGoMod(workspaceRoot) {
		return []string{"go", "test", "./..."}, true
	}
	if hasCargo(workspaceRoot) {
		return []string{"cargo", "test"}, true
	}
	if hasPkg && pkg.Scripts["build"] != "" {
		return []string{pkg.manager(workspaceRoot), "run", "build"}, true
	}
	return nil, false
}

// SplitCommand splits a command line into arguments. Single or double quotes
// keep an argument together. A backslash is an ordinary character, because it
// separates directories on Windows.
func SplitCommand(s string) []string {
	var argv []string
	var cur strings.Builder
	var quote rune
	inArg := false
	for _, r := range s {
		switch {
		case quote != 0 && r == quote:
			quote = 0
		case quote != 0:
			cur.WriteRune(r)
		case r == '"' || r == '\'':
			quote, inArg = r, true
		case unicode.IsSpace(r):
			if inArg {
				argv = append(argv, cur.String())
				cur.Reset()
				inArg = false
			}
		default:
			cur.WriteRune(r)
			inArg = true
		}
	}
	if inArg {
		argv = append(argv, cur.String())
	}
	return argv
}

type packageJSON struct {
	Scripts map[string]string `json:"scripts"`
	// Manager is the package manager the project pins, such as "pnpm@9.1.0".
	Manager string `json:"packageManager"`
	broken  bool
}

// readPackage reads package.json. A file that does not parse is still reported as present.
func readPackage(root string) (packageJSON, bool) {
	b, err := os.ReadFile(filepath.Join(root, "package.json")) //nolint:gosec // G304: fixed name in the workspace root
	if err != nil {
		return packageJSON{}, false
	}
	var pkg packageJSON
	if err := json.Unmarshal(b, &pkg); err != nil {
		return packageJSON{broken: true}, true
	}
	return pkg, true
}

// hasTest reports whether the test script is worth running. The placeholder from npm init is not.
// An unreadable package.json counts, so that the package manager reports what is wrong with it.
func (p packageJSON) hasTest() bool {
	script := p.Scripts["test"]
	return p.broken || (script != "" && !strings.Contains(script, "no test specified"))
}

// testCommand runs the test script. "bun test" would start Bun's own test runner.
func (p packageJSON) testCommand(root string) []string {
	manager := p.manager(root)
	if manager == "bun" {
		return []string{manager, "run", "test"}
	}
	return []string{manager, "test"}
}

// manager returns the program that runs the package scripts: the one the project
// pins, else the one whose lockfile is present, else npm.
func (p packageJSON) manager(root string) string {
	if name, _, _ := strings.Cut(p.Manager, "@"); name != "" {
		return name
	}
	for _, lock := range []struct{ file, manager string }{
		{"pnpm-lock.yaml", "pnpm"}, {"yarn.lock", "yarn"}, {"bun.lock", "bun"}, {"bun.lockb", "bun"},
	} {
		if _, err := os.Stat(filepath.Join(root, lock.file)); err == nil {
			return lock.manager
		}
	}
	return "npm"
}

var makeTestTarget = regexp.MustCompile(`(?m)^test[ \t]*:([^=]|$)`)

func makeTest(root string) []string {
	if fileMatches(filepath.Join(root, "Makefile"), makeTestTarget) {
		return []string{"make", "test"}
	}
	return nil
}

var mentionsPytest = regexp.MustCompile(`\bpytest\b`)

func hasPytest(root string) bool {
	if _, err := os.Stat(filepath.Join(root, "pytest.ini")); err == nil {
		return true
	}
	for _, name := range []string{"pyproject.toml", "setup.cfg", "tox.ini"} {
		if fileMatches(filepath.Join(root, name), mentionsPytest) {
			return true
		}
	}
	return false
}

func fileMatches(path string, pattern *regexp.Regexp) bool {
	b, err := os.ReadFile(path) //nolint:gosec // G304: fixed name in the workspace root
	return err == nil && pattern.Match(b)
}

func hasGoMod(root string) bool {
	st, err := os.Stat(filepath.Join(root, "go.mod"))
	return err == nil && !st.IsDir()
}

func hasCargo(root string) bool {
	_, err := os.Stat(filepath.Join(root, "Cargo.toml"))
	return err == nil
}

// CommandExists checks whether argv[0] is on PATH.
func CommandExists(argv []string) bool {
	if len(argv) == 0 {
		return false
	}
	_, err := exec.LookPath(argv[0])
	return err == nil
}
