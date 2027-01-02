package verifier

import (
	"path"
	"path/filepath"
	"strings"
	"unicode"

	ignore "github.com/sabhiram/go-gitignore"
)

// TestPaths tells tests from other files. The zero value and nil use only the
// naming conventions of [ProtectedTestPath].
type TestPaths struct {
	extra, not *ignore.GitIgnore
}

// NewTestPaths adds a project's own patterns, in .gitignore syntax, to the naming
// conventions. A pattern that starts with "!" names files that are not tests.
func NewTestPaths(patterns []string) *TestPaths {
	var extra, not []string
	for _, pattern := range patterns {
		if rest, negated := strings.CutPrefix(pattern, "!"); negated {
			not = append(not, rest)
		} else {
			extra = append(extra, pattern)
		}
	}
	return &TestPaths{extra: ignore.CompileIgnoreLines(extra...), not: ignore.CompileIgnoreLines(not...)}
}

// Match reports whether the workspace path rel is a test file.
func (t *TestPaths) Match(rel string) bool {
	rel = cleanGamingPath(rel)
	if t != nil && t.extra != nil && t.extra.MatchesPath(rel) {
		return true
	}
	if t != nil && t.not != nil && t.not.MatchesPath(rel) {
		return false
	}
	return ProtectedTestPath(rel)
}

// ProtectedTestPath reports whether a path looks like a test in any language: a
// directory or file name that starts or ends with the word test or tests, such as
// FooTest.java, foo_test.exs, test_foo.py or Foo.Tests/, or that ends with spec.
func ProtectedTestPath(rel string) bool {
	rel = cleanGamingPath(rel)
	dir, base := path.Split(rel)
	for _, part := range strings.Split(strings.Trim(dir, "/"), "/") {
		if words := NameWords(part); isTestName(words) || len(words) == 1 && isSpecWord(words[0]) {
			return true
		}
	}
	ext := path.Ext(base)
	if ext == ".go" {
		return strings.HasSuffix(base, "_test.go")
	}
	words := NameWords(strings.TrimSuffix(base, ext))
	return isTestName(words) || base == "conftest.py"
}

func isTestName(words []string) bool {
	if len(words) == 0 {
		return false
	}
	first, last := words[0], words[len(words)-1]
	return isTestWord(first) || isTestWord(last) || len(words) > 1 && isSpecWord(last)
}

func isTestWord(w string) bool { return w == "test" || w == "tests" }

func isSpecWord(w string) bool { return w == "spec" || w == "specs" }

// NameWords splits the name of a file or a symbol into lower-case words at punctuation and at the
// capital letters of camel case.
func NameWords(name string) []string {
	var words []string
	var cur []rune
	flush := func() {
		if len(cur) > 0 {
			words = append(words, strings.ToLower(string(cur)))
			cur = nil
		}
	}
	runes := []rune(name)
	for i, r := range runes {
		if !unicode.IsLetter(r) && !unicode.IsDigit(r) {
			flush()
			continue
		}
		if unicode.IsUpper(r) && i > 0 && (unicode.IsLower(runes[i-1]) || unicode.IsDigit(runes[i-1]) ||
			i+1 < len(runes) && unicode.IsUpper(runes[i-1]) && unicode.IsLower(runes[i+1])) {
			flush()
		}
		cur = append(cur, r)
	}
	flush()
	return words
}

// ProtectedConfigPath reports whether a path controls tests, verification, CI,
// or repository hooks.
func ProtectedConfigPath(rel string) bool {
	rel = cleanGamingPath(rel)
	parts := strings.Split(rel, "/")
	for i, part := range parts {
		switch part {
		case ".circleci", ".buildkite", ".husky", ".hooks":
			return true
		case ".github":
			if i+1 < len(parts) && parts[i+1] == "workflows" {
				return true
			}
		}
	}
	base := path.Base(rel)
	lowerBase := strings.ToLower(base)
	switch lowerBase {
	case "muxon.toml", "package.json", "makefile", "pyproject.toml", "setup.cfg",
		"pytest.ini", "tox.ini", ".coveragerc", ".pre-commit-config.yaml",
		".gitlab-ci.yml", ".travis.yml", "azure-pipelines.yml", "jenkinsfile", "appveyor.yml":
		return true
	}
	for _, prefix := range []string{
		"jest.config.", "vitest.config.", "playwright.config.", "cypress.config.",
		"karma.conf.", "nyc.config.",
	} {
		if strings.HasPrefix(lowerBase, prefix) {
			return true
		}
	}
	return false
}

func cleanGamingPath(rel string) string {
	return path.Clean(filepath.ToSlash(rel))
}
