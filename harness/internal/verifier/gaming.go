package verifier

import (
	"path"
	"path/filepath"
	"strings"
)

// ProtectedTestPath reports whether a path is a protected test file or is
// beneath a test directory.
func ProtectedTestPath(rel string) bool {
	rel = cleanGamingPath(rel)
	parts := strings.Split(rel, "/")
	for _, part := range parts {
		switch part {
		case "test", "tests", "__tests__", "spec":
			return true
		}
	}
	base := path.Base(rel)
	if strings.HasSuffix(base, "_test.go") || strings.HasSuffix(base, "_test.py") {
		return true
	}
	if strings.Contains(base, ".test.") || strings.Contains(base, ".spec.") {
		return true
	}
	if strings.HasPrefix(base, "test_") && strings.HasSuffix(base, ".py") {
		return true
	}
	return base == "conftest.py"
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

// NoteTestEdit records a protected test edit for the session summary.
func NoteTestEdit(session interface{ SetProtectedTestEdit() }, path string) {
	if ProtectedTestPath(path) {
		session.SetProtectedTestEdit()
		if recorder, ok := session.(interface{ NoteProtectedFileChange(string) }); ok {
			recorder.NoteProtectedFileChange(path)
		}
	}
}

func cleanGamingPath(rel string) string {
	return path.Clean(filepath.ToSlash(rel))
}
