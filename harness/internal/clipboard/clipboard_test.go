package clipboard

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
	"unicode/utf16"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

// fakeData names the folder with what a fake clipboard program prints.
const fakeData = "MUXON_FAKE_CLIPBOARD"

// TestMain lets this program play the clipboard programs of the system, so that no test
// reads the clipboard of the user.
func TestMain(m *testing.M) {
	name := strings.TrimSuffix(filepath.Base(os.Args[0]), ".exe")
	if slices.Contains([]string{"wl-paste", "xclip", "osascript"}, name) {
		os.Exit(playProgram(name, os.Args[len(os.Args)-1]))
	}
	os.Exit(m.Run())
}

func playProgram(name, kind string) int {
	if name == "osascript" {
		kind = name
	}
	if kind == "--list-types" || kind == "TARGETS" {
		kind = "kinds"
	}
	data, err := os.ReadFile(filepath.Join(os.Getenv(fakeData), strings.ReplaceAll(kind, "/", "_")))
	if err != nil {
		fmt.Fprintln(os.Stderr, "Nothing is copied")
		return 1
	}
	if string(data) == "hang" {
		time.Sleep(time.Minute)
	}
	_, _ = os.Stdout.Write(data)
	return 0
}

// fake puts only the named programs on the PATH, which print content for each kind.
func fake(t *testing.T, programs []string, content map[string]string) {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	bin, data := t.TempDir(), t.TempDir()
	for _, name := range programs {
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		whole, err := os.ReadFile(self)
		if err != nil {
			t.Fatal(err)
		}
		testutil.WriteExecutable(t, filepath.Join(bin, name), string(whole))
	}
	for kind, text := range content {
		if err := os.WriteFile(filepath.Join(data, strings.ReplaceAll(kind, "/", "_")), []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv(fakeData, data)
}

func environment(set ...string) func(string) string {
	return func(name string) string {
		if slices.Contains(set, name) {
			return "zorp"
		}
		return ""
	}
}

func TestReadUnix(t *testing.T) {
	wayland, x11 := environment("WAYLAND_DISPLAY"), environment("DISPLAY")
	both := environment("WAYLAND_DISPLAY", "DISPLAY")
	for name, tt := range map[string]struct {
		getenv   func(string) string
		programs []string
		content  map[string]string
		image    string
		files    []string
		problem  string
	}{
		"wayland":            {getenv: both, programs: []string{"wl-paste"}, content: map[string]string{"kinds": "text/html\nimage/jpeg\nimage/png\n", "image/png": "\x89a\n\x00"}, image: "\x89a\n\x00"},
		"x11":                {getenv: x11, programs: []string{"xclip"}, content: map[string]string{"kinds": "TARGETS\nimage/bmp\n", "image/bmp": "BM"}, image: "BM"},
		"x11 under wayland":  {getenv: both, programs: []string{"xclip"}, content: map[string]string{"kinds": "image/png", "image/png": "a"}, image: "a"},
		"an unknown kind":    {getenv: x11, programs: []string{"xclip"}, content: map[string]string{"kinds": "image/zorp", "image/zorp": "a"}, image: "a"},
		"files":              {getenv: x11, programs: []string{"xclip"}, content: map[string]string{"kinds": "image/png\ntext/uri-list", "text/uri-list": "# x\r\nfile:///a%20b/c.png\r\nfile://localhost/d\r\nfile://zorp/e\r\nhttps://zorp.invalid/f.png\r\n"}, files: []string{"/a b/c.png", "/d"}},
		"a link":             {getenv: x11, programs: []string{"xclip"}, content: map[string]string{"kinds": "text/uri-list\nimage/png", "text/uri-list": "https://zorp.invalid/f.png", "image/png": "a"}, image: "a"},
		"text":               {getenv: wayland, programs: []string{"wl-paste"}, content: map[string]string{"kinds": "text/plain"}},
		"empty":              {getenv: wayland, programs: []string{"wl-paste"}, problem: "wl-paste could not read the clipboard: Nothing is copied"},
		"no tool":            {getenv: both, problem: "install wl-clipboard or xclip"},
		"no tool on wayland": {getenv: wayland, programs: []string{"xclip"}, problem: "install wl-clipboard"},
		"no desktop":         {getenv: environment(), programs: []string{"xclip"}, problem: "no desktop"},
		"ssh":                {getenv: environment("SSH_CONNECTION"), programs: []string{"xclip"}, problem: "over SSH"},
		"ssh with a screen":  {getenv: environment("SSH_CONNECTION", "DISPLAY"), programs: []string{"xclip"}, content: map[string]string{"kinds": "image/png", "image/png": "a"}, image: "a"},
	} {
		t.Run(name, func(t *testing.T) {
			fake(t, tt.programs, tt.content)
			got, err := read(t.Context(), "zorp", tt.getenv)
			if string(got.Image) != tt.image || !slices.Equal(got.Files, tt.files) || got.Bitmap != nil {
				t.Errorf("read() = %+v", got)
			}
			if tt.problem == "" && err != nil || tt.problem != "" && (err == nil || !strings.Contains(err.Error(), tt.problem)) {
				t.Errorf("read() = %v, want %q", err, tt.problem)
			}
		})
	}
}

func TestReadMac(t *testing.T) {
	for name, tt := range map[string]struct {
		out, image string
		files      []string
		fails      bool
	}{
		"picture": {out: `{"image":"iVBORw=="}`, image: "\x89PNG"},
		"files":   {out: `{"files":["/a b/c.png","/d"]}`, files: []string{"/a b/c.png", "/d"}},
		"text":    {out: "{}"},
		"unclear": {out: "zorp", fails: true},
	} {
		t.Run(name, func(t *testing.T) {
			fake(t, []string{"osascript"}, map[string]string{"osascript": tt.out})
			got, err := read(t.Context(), "darwin", environment())
			if string(got.Image) != tt.image || !slices.Equal(got.Files, tt.files) || (err != nil) != tt.fails {
				t.Errorf("read() = %+v, %v", got, err)
			}
		})
	}
	fake(t, nil, nil)
	if _, err := read(t.Context(), "darwin", environment()); err == nil || !strings.Contains(err.Error(), "osascript") {
		t.Errorf("without osascript: %v", err)
	}
}

func TestReadOverSSH(t *testing.T) {
	for _, system := range []string{"windows", "darwin"} {
		if _, err := read(t.Context(), system, environment("SSH_TTY")); !errors.Is(err, errRemote) {
			t.Errorf("%s: %v", system, err)
		}
	}
}

func TestReadIsBounded(t *testing.T) {
	fake(t, []string{"xclip"}, map[string]string{"kinds": "hang"})
	started := time.Now()
	if _, err := readWithin(t.Context(), 500*time.Millisecond, "zorp", environment("DISPLAY")); !errors.Is(err, errSlow) {
		t.Errorf("a program that hangs gives %v", err)
	}
	if took := time.Since(started); took > 20*time.Second {
		t.Errorf("it took %s", took)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if _, err := readWithin(ctx, time.Minute, "zorp", environment("DISPLAY")); !errors.Is(err, context.Canceled) {
		t.Errorf("after closing the chat: %v", err)
	}
	full := &limited{}
	full.data.Write(make([]byte, 1<<10))
	if _, err := full.Write(make([]byte, maxOutput)); !errors.Is(err, errLarge) || !full.full || full.data.Len() != 1<<10 {
		t.Errorf("too much output gives %v", err)
	}
}

// dropFiles is a CF_HDROP with paths.
func dropFiles(wide bool, files ...string) []byte {
	text := strings.Join(files, "\x00") + "\x00\x00"
	data := make([]byte, dropHeader)
	binary.LittleEndian.PutUint32(data, dropHeader)
	if !wide {
		return append(data, text...)
	}
	data[16] = 1
	for _, unit := range utf16.Encode([]rune(text)) {
		data = binary.LittleEndian.AppendUint16(data, unit)
	}
	return data
}

func TestParseDropFiles(t *testing.T) {
	files := []string{`C:\a b\ü.png`, `D:\😀.zorp`}
	if got := parseDropFiles(append(dropFiles(true, files...), 1, 2, 3)); !slices.Equal(got, files) {
		t.Errorf("wide: %q", got)
	}
	if got := parseDropFiles(dropFiles(false, `C:\a.png`)); !slices.Equal(got, []string{`C:\a.png`}) {
		t.Errorf("narrow: %q", got)
	}
	outside := dropFiles(true, files...)
	outside[1] = 0xff
	for name, data := range map[string][]byte{"nothing": nil, "short": make([]byte, 19), "no paths": dropFiles(true), "outside": outside, "only a header": make([]byte, 20)} {
		if got := parseDropFiles(data); len(got) != 0 {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// TestRealClipboard reads the clipboard of the user, so it runs only when asked to.
func TestRealClipboard(t *testing.T) {
	if os.Getenv("MUXON_TEST_CLIPBOARD") == "" {
		t.Skip("set MUXON_TEST_CLIPBOARD=1 to read your real clipboard")
	}
	got, err := Read(t.Context())
	t.Logf("%d files, a picture of %d bytes, a bitmap of %d bytes, %v", len(got.Files), len(got.Image), len(got.Bitmap), err)
}
