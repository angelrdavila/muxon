package browser

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestFind(t *testing.T) {
	folder := t.TempDir()
	odd := filepath.Join(folder, "my browser", "übrowser.exe")
	if err := os.MkdirAll(filepath.Dir(odd), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(odd, nil, 0o700); err != nil { //nolint:gosec // It has to be a program.
		t.Fatal(err)
	}
	missing := filepath.Join(folder, "none")
	for _, tc := range []struct {
		name, path string
		common     []string
		want       string
		fails      []string
	}{
		{name: "the setting comes first", path: odd, common: []string{missing}, want: odd},
		{name: "the first common one", common: []string{missing, odd}, want: odd},
		{name: "none", common: []string{missing, "no-such-browser"}, fails: []string{"no browser was found", missing, "no-such-browser", "[browser] path", "config.toml"}},
		{name: "a wrong setting", path: missing, common: []string{odd}, fails: []string{"[browser] path", missing}},
		{name: "a folder", path: folder, fails: []string{"is a folder"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, err := find(tc.path, tc.common)
			if got != tc.want || (err != nil) != (len(tc.fails) > 0) {
				t.Fatalf("got %q, %v; want %q", got, err, tc.want)
			}
			for _, words := range tc.fails {
				if !strings.Contains(err.Error(), words) {
					t.Errorf("the error does not say %q: %v", words, err)
				}
			}
		})
	}
}

func TestFindGivesATestNoInstalledBrowser(t *testing.T) {
	t.Setenv(testsUseBrowser, "")
	if got, err := Find(""); err == nil || !strings.Contains(err.Error(), testsUseBrowser) {
		t.Errorf("Find() = %q, %v; want an error that names %s", got, err, testsUseBrowser)
	}
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if got, err := Find(program); err != nil || got != program {
		t.Errorf("Find(%q) = %q, %v; want the named program", program, got, err)
	}
}

func TestInstalledHasAListForEachSystem(t *testing.T) {
	env := func(name string) string {
		return map[string]string{"HOME": "/home/ada", "ProgramFiles": `C:\Program Files`, "ProgramFiles(x86)": `C:\Program Files (x86)`}[name]
	}
	for goos, want := range map[string]string{
		"darwin":  filepath.Join("/Applications", "Google Chrome.app", "Contents", "MacOS", "Google Chrome"),
		"windows": `C:\Program Files (x86)\Microsoft\Edge\Application\msedge.exe`,
		"linux":   "chromium",
		"plan9":   "chromium",
	} {
		if got := installed(goos, env); !slices.Contains(got, want) {
			t.Errorf("%s: %v does not have %s", goos, got, want)
		}
	}
}

func TestArguments(t *testing.T) {
	args := arguments("/tmp/p", Options{Args: []string{"--lang=de", "--disable-features=Mine", "--window-size=300,400", "--new-list=a"}})
	if !slices.Contains(args, "--headless") || !slices.Contains(args, "--user-data-dir=/tmp/p") {
		t.Errorf("got %v", args)
	}
	if slices.ContainsFunc(args, func(arg string) bool { return strings.HasPrefix(arg, "--no-sandbox") }) {
		t.Error("the sandbox of the browser is off")
	}
	var features, sizes []string
	for _, arg := range args {
		if strings.HasPrefix(arg, "--disable-features=") {
			features = append(features, arg)
		}
		if strings.HasPrefix(arg, "--window-size=") {
			sizes = append(sizes, arg)
		}
	}
	if len(features) != 1 || !strings.HasSuffix(features[0], ",Mine") || !strings.Contains(features[0], "HttpsUpgrades") {
		t.Errorf("the features are %v, want one list with both", features)
	}
	if sizes[len(sizes)-1] != "--window-size=300,400" || args[len(args)-1] != "--new-list=a" {
		t.Errorf("the flags of the user are not the last ones: %v", args)
	}
	if visible := arguments("p", Options{Visible: true}); slices.Contains(visible, "--headless") {
		t.Error("a visible browser has no window")
	}
	if flags[len(flags)-2] != arguments("p", Options{})[len(flags)-2] {
		t.Error("the flags of one browser changed those of the next")
	}
}

func TestProfile(t *testing.T) {
	profile, err := newProfile(false)
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(filepath.Join(profile, "Default", "Preferences")) //nolint:gosec // The test made it.
	if err != nil || !json.Valid(content) {
		t.Errorf("the settings are %q, %v", content, err)
	}
	if err := removeAll(profile); err != nil {
		t.Error(err)
	}
}

// script writes a program that takes the place of a browser.
func script(t *testing.T, content string) string {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("the browser of this test is a shell script")
	}
	path := filepath.Join(t.TempDir(), "a browser 'é'")
	if err := os.WriteFile(path, []byte("#!/bin/sh\n"+content), 0o700); err != nil { //nolint:gosec // It has to be a program.
		t.Fatal(err)
	}
	return path
}

func TestStartFails(t *testing.T) {
	t.Parallel()
	page := address(t, "http://localhost:1/")
	for name, tc := range map[string]struct{ path, want string }{
		"ends at once": {script(t, "echo 'no display [e1]' >&2; exit 3"), `it ended at once (exit status 3). Its last output was "no display [e1]"`},
		"no program":   {filepath.Join(t.TempDir(), "none"), "[browser] path"},
	} {
		b := New(Options{Path: tc.path})
		_, err := b.Open(t.Context(), anywhere, page)
		if err == nil || !strings.Contains(err.Error(), tc.want) {
			t.Errorf("%s: got %v, want %s", name, err, tc.want)
		}
		if err := b.Close(); err != nil {
			t.Error(name, err)
		}
	}
}

// TestStartIsCancelled starts a program that never answers. TestMain sees when its
// profile is left.
func TestStartIsCancelled(t *testing.T) {
	t.Parallel()
	path := script(t, "sleep 600")
	ctx, cancel := context.WithTimeout(t.Context(), 300*time.Millisecond)
	defer cancel()
	b := New(Options{Path: path})
	start := time.Now()
	if _, err := b.Open(ctx, anywhere, address(t, "http://localhost:1/")); !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("got %v", err)
	}
	if took := time.Since(start); took > 8*time.Second {
		t.Errorf("took %s", took)
	}

	closing := make(chan error, 1)
	time.AfterFunc(300*time.Millisecond, func() { closing <- b.Close() })
	if _, err := b.Open(t.Context(), anywhere, address(t, "http://localhost:1/")); !errors.Is(err, ErrClosed) {
		t.Errorf("got %v when it was closed during the start", err)
	}
	if err := <-closing; err != nil {
		t.Error(err)
	}
}

// TestBrowserAtAnOddPath starts the browser through a program that no list names, and
// looks at the environment that it gets.
func TestBrowserAtAnOddPath(t *testing.T) {
	const key = "MUXON_TEST_BROWSER_SECRET"
	t.Setenv(key, "s3cret")
	newBrowser(t)
	program, err := Find("")
	if err != nil {
		t.Fatal(err)
	}
	seen := filepath.Join(t.TempDir(), "env")
	b := New(Options{Path: script(t, "env > '"+seen+"'\nexec '"+program+"' \"$@\"\n"), ScrubKeys: []string{key}})
	closeAfter(t, b)
	s := newSite(t, map[string]string{"/": `<h1>Home</h1>`})
	v, err := b.Open(t.Context(), anywhere, address(t, s.URL))
	if err != nil || !strings.Contains(v.Outline, `heading "Home"`) {
		t.Fatalf("got %v, %v", v, err)
	}
	env, err := os.ReadFile(seen) //nolint:gosec // The test made it.
	if err != nil || !strings.Contains(string(env), "PATH=") || strings.Contains(string(env), key) {
		t.Errorf("the browser got a secret from the environment, or no environment (%v)", err)
	}
}
