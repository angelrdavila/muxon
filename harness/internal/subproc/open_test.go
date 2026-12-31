package subproc

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"
)

func TestOpenCommands(t *testing.T) {
	const page = "http://127.0.0.1:1/zorp/"
	mine := filepath.Join(t.TempDir(), "my browser")
	if err := os.WriteFile(mine, []byte("#!/bin/sh\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	list := func(entries ...string) string { return strings.Join(entries, string(os.PathListSeparator)) }
	linux := [][]string{{"xdg-open", page}, {"gio", "open", page}, {"x-www-browser", page}, {"wslview", page}}
	for _, tt := range []struct {
		name, system string
		env          map[string]string
		want         [][]string
	}{
		{"macOS", "darwin", nil, [][]string{{"open", page}}},
		{"Windows", "windows", nil, [][]string{{"rundll32", "url.dll,FileProtocolHandler", page}}},
		{"X11", "linux", map[string]string{"DISPLAY": ":0"}, linux},
		{"Wayland", "linux", map[string]string{"WAYLAND_DISPLAY": "wayland-0"}, linux},
		{"a system that no list names", "zorpos", map[string]string{"DISPLAY": ":0"}, linux},
		{"no display", "linux", nil, [][]string{{"wslview", page}}},
		{"own choices first", "darwin", map[string]string{"BROWSER": list("", "zorp", "zorp --at=%s --new")}, [][]string{
			{"zorp", page}, {"zorp", "--at=" + page, "--new"}, {"open", page},
		}},
	} {
		t.Run(tt.name, func(t *testing.T) {
			getenv := func(key string) string { return tt.env[key] }
			got := append(browserCommands(getenv, page), openCommands(tt.system, getenv, page)...)
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("commands = %q, want %q", got, tt.want)
			}
		})
	}
	if _, err := exec.LookPath(mine); err == nil {
		if got := browserCommand(mine, page); !reflect.DeepEqual(got, []string{mine, page}) {
			t.Errorf("a program with a space in its path = %q", got)
		}
	}
}

func TestLaunchFirstSaysWhyItFailed(t *testing.T) {
	const gone = "zorp-that-is-not-installed"
	if err := launchFirst([][]string{{gone, "x"}}); err == nil || err.Error() != "found none that can be started from here" {
		t.Errorf("without a program: %v", err)
	}
	t.Setenv("MUXON_LAUNCH_HELPER", "fail")
	fails := []string{os.Args[0], "-test.run=^TestLaunchHelper$"}
	if err := launchFirst([][]string{{gone}, fails}); err == nil || !strings.Contains(err.Error(), "exit status 3") {
		t.Errorf("a program that fails: %v", err)
	}
	works := []string{os.Args[0], "-test.run=^$"}
	if err := launchFirst([][]string{fails, works}); err != nil {
		t.Errorf("the second program works: %v", err)
	}
}

func TestOpenDocumentRunsNoProgram(t *testing.T) {
	programs := map[string]bool{"zorp.sh": true, "zorp.desktop": true, "zorp.txt": false}
	if runtime.GOOS == "windows" {
		programs = map[string]bool{"zorp.bat": true, "zorp.EXE": true, "zorp.lnk": true, "zorp.txt": false, "zorp.docx": false, "zorp": false}
	}
	for name, want := range programs {
		file := filepath.Join(t.TempDir(), name)
		mode := os.FileMode(0o644)
		if want {
			mode = 0o755
		}
		if err := os.WriteFile(file, []byte("echo zorp"), mode); err != nil {
			t.Fatal(err)
		}
		if got, err := isProgram(file); err != nil || got != want {
			t.Errorf("isProgram(%s) = %t, %v, want %t", name, got, err, want)
		}
		if want {
			if err := OpenDocument(file); !errors.Is(err, ErrProgram) {
				t.Errorf("OpenDocument(%s) = %v", name, err)
			}
		}
	}
}
