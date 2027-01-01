package browser

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
)

// testsUseBrowser is the environment variable that lets a Go test use the installed browser.
// The package testutil reads it too.
const testsUseBrowser = "MUXON_REQUIRE_BROWSER"

// Find returns the browser to start: path when it is set, or the first common one that
// is installed. In a Go test there is no installed browser unless MUXON_REQUIRE_BROWSER is
// set, so that a test which does not ask for one never opens it on the user's computer.
func Find(path string) (string, error) {
	if path == "" && testing.Testing() && os.Getenv(testsUseBrowser) == "" {
		return "", fmt.Errorf("no browser was found, because a test uses an installed one only when %s is set", testsUseBrowser)
	}
	return find(path, installed(runtime.GOOS, os.Getenv))
}

func find(path string, common []string) (string, error) {
	if path != "" {
		program, err := lookUp(path)
		if err != nil {
			return "", fmt.Errorf("the browser that [browser] path in ~/.muxon/config.toml names can't be used: %w", err)
		}
		return program, nil
	}
	for _, name := range common {
		if program, err := lookUp(name); err == nil {
			return program, nil
		}
	}
	return "", fmt.Errorf("no browser was found. Looked for %s. Install a Chromium browser, or name one in "+
		"~/.muxon/config.toml: [browser] path = \"/path/to/the/program\"", strings.Join(common, ", "))
}

func lookUp(name string) (string, error) {
	if info, err := os.Stat(name); err == nil && info.IsDir() {
		return "", fmt.Errorf("%s is a folder; name the program in it", name)
	}
	program, err := exec.LookPath(name)
	switch {
	case errors.Is(err, exec.ErrDot):
		return "", fmt.Errorf("%s is in the current folder; write its whole path", name)
	case err != nil:
		return "", fmt.Errorf("%s: %w", name, err)
	}
	return program, nil
}

// installed lists where the common Chromium browsers are, the most likely first. It is
// only a shortcut: any other one works when the user names it.
func installed(goos string, env func(string) string) []string {
	switch goos {
	case "darwin":
		var paths []string
		for _, app := range []string{"Google Chrome", "Chromium", "Microsoft Edge", "Brave Browser", "Vivaldi"} {
			for _, folder := range []string{"/Applications", filepath.Join(env("HOME"), "Applications")} {
				paths = append(paths, filepath.Join(folder, app+".app", "Contents", "MacOS", app))
			}
		}
		return append(paths, "chromium")
	case "windows":
		var paths []string
		for _, program := range []string{
			`Google\Chrome\Application\chrome.exe`, `Chromium\Application\chrome.exe`,
			`Microsoft\Edge\Application\msedge.exe`, `BraveSoftware\Brave-Browser\Application\brave.exe`,
			`Vivaldi\Application\vivaldi.exe`,
		} {
			for _, folder := range []string{"ProgramFiles", "ProgramFiles(x86)", "LocalAppData"} {
				if dir := env(folder); dir != "" {
					paths = append(paths, dir+`\`+program)
				}
			}
		}
		return slices.Compact(paths)
	default:
		return []string{
			"google-chrome", "google-chrome-stable", "chromium", "chromium-browser",
			"microsoft-edge", "microsoft-edge-stable", "brave-browser", "vivaldi",
		}
	}
}
