package llamacpp

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestBuilds(t *testing.T) {
	names := []string{
		"llama-b9-bin-win-cpu-x64.zip", "llama-b9-bin-win-cuda-12.4-x64.zip", "llama-b9-bin-win-vulkan-x64.zip", "llama-b9-bin-win-cpu-arm64.zip",
		"cudart-llama-bin-win-cuda-12.4-x64.zip", "llama-b9-bin-macos-arm64.tar.gz", "llama-b9-bin-ubuntu-x64.tar.gz",
		"llama-b9-bin-ubuntu-vulkan-x64.tar.gz", "llama-b9-xcframework.zip", "llama-b9-bin-plan9-riscv64.tar.gz", "nightly-tag.txt",
	}
	tests := []struct {
		goos, goarch string
		want         []string
	}{
		{"windows", "amd64", []string{"llama-b9-bin-win-vulkan-x64.zip", "llama-b9-bin-win-cpu-x64.zip"}},
		{"windows", "arm64", []string{"llama-b9-bin-win-cpu-arm64.zip"}},
		{"darwin", "arm64", []string{"llama-b9-bin-macos-arm64.tar.gz"}},
		{"linux", "amd64", []string{"llama-b9-bin-ubuntu-vulkan-x64.tar.gz", "llama-b9-bin-ubuntu-x64.tar.gz"}},
		{"plan9", "riscv64", []string{"llama-b9-bin-plan9-riscv64.tar.gz"}},
		{"linux", "riscv64", nil},
	}
	var assets []asset
	for _, name := range names {
		assets = append(assets, asset{Name: name})
	}
	for _, tt := range tests {
		var got []string
		for _, a := range builds(assets, tt.goos, tt.goarch) {
			got = append(got, a.Name)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("builds for %s, %s = %q, want %q", tt.goos, tt.goarch, got, tt.want)
		}
	}
}

// releases is a site with releases of llama.cpp for this computer.
type releases struct {
	url string
	// answers are the bodies by path.
	answers map[string][]byte
}

func newReleases(t *testing.T) *releases {
	r := &releases{answers: map[string][]byte{}}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		body, ok := r.answers[req.URL.Path]
		if !ok {
			http.NotFound(w, req)
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	r.url = srv.URL
	return r
}

// add adds a release that has an archive for this computer, with these files.
func (r *releases) add(t *testing.T, tag string, files map[string][]byte) release {
	t.Helper()
	name := "llama-" + tag + "-bin-" + runtime.GOOS + "-" + runtime.GOARCH + ".zip"
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for path, content := range files {
		h := &zip.FileHeader{Name: path}
		h.SetMode(0o755)
		w, err := archive.CreateHeader(h)
		if err == nil {
			_, err = w.Write(content)
		}
		if err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(out.Bytes())
	r.answers["/files/"+name] = out.Bytes()
	made := release{Tag: tag, Assets: []asset{{Name: name, URL: r.url + "/files/" + name, Digest: "sha256:" + hex.EncodeToString(sum[:]), Size: int64(out.Len())}}}
	r.answer(t, "/releases/tags/"+tag, made)
	return made
}

func (r *releases) answer(t *testing.T, path string, body any) {
	t.Helper()
	text, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	r.answers[path] = text
}

func programName() string {
	if runtime.GOOS == "windows" {
		return serverName + ".exe"
	}
	return serverName
}

// ownProgram returns the files of an archive with the stand-in for llama-server.
func ownProgram(t *testing.T) map[string][]byte {
	t.Helper()
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	content, err := os.ReadFile(self)
	if err != nil {
		t.Fatal(err)
	}
	return map[string][]byte{"build/" + programName(): content}
}

func TestInstall(t *testing.T) {
	site := newReleases(t)
	t.Setenv("MUXON_HOME", t.TempDir())
	t.Setenv("PATH", "")
	testutil.MarkLlamaServer(t, testutil.LlamaWorks)
	e := newEngine("llamacpp")
	e.releases, e.web.pause = site.url+"/releases", time.Millisecond

	site.answer(t, "/releases/latest", release{Tag: "v1"})
	site.answer(t, "/releases", []release{})
	_, err := e.program(t.Context(), false, func(Progress) {})
	if err == nil || !strings.Contains(err.Error(), "no ready program for this computer") || !strings.Contains(err.Error(), "[llamacpp] path") {
		t.Fatalf("without a build the error is %v", err)
	}

	first := site.add(t, "b1", ownProgram(t))
	site.answers["/files/nightly-tag.txt"] = []byte("b1\n")
	site.answer(t, "/releases/latest", release{Tag: "v1", Assets: []asset{{Name: "nightly-tag.txt", URL: site.url + "/files/nightly-tag.txt"}}})
	told := Progress{}
	one, err := e.program(t.Context(), false, func(p Progress) { told = p })
	if err != nil {
		t.Fatal(err)
	}
	if told.Name != "llama.cpp b1" || told.Done != first.Assets[0].Size || told.Done != told.Total {
		t.Errorf("the last progress is %+v", told)
	}

	site.answer(t, "/releases/latest", site.add(t, "b2", ownProgram(t)))
	if again, err := e.program(t.Context(), true, func(Progress) {}); err != nil || again != one {
		t.Errorf("soon after, the program is %s, %v; want %s", again, err, one)
	}
	bin := filepath.Join(os.Getenv("MUXON_HOME"), "llamacpp", "bin")
	age := func() {
		old := time.Now().Add(-2 * updateAfter)
		if err := os.Chtimes(filepath.Join(bin, currentFile), old, old); err != nil {
			t.Fatal(err)
		}
	}
	age()
	two, err := e.program(t.Context(), true, func(Progress) {})
	if err != nil || two == one {
		t.Fatalf("the update gave %s, %v", two, err)
	}
	if _, err := os.Stat(one); err != nil {
		t.Errorf("another muxon may still run the program before: %v", err)
	}

	site.answer(t, "/releases/latest", site.add(t, "b3", map[string][]byte{"readme": nil}))
	age()
	if got, err := e.program(t.Context(), true, func(Progress) {}); err != nil || got != two {
		t.Errorf("after an update that fails the program is %s, %v; want %s", got, err, two)
	}
	site.answer(t, "/releases/latest", site.add(t, "b4", ownProgram(t)))
	age()
	if _, err := e.program(t.Context(), true, func(Progress) {}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(one); !os.IsNotExist(err) {
		t.Errorf("the oldest program is still there: %v", err)
	}
	if left, _ := filepath.Glob(filepath.Join(bin, "*")); len(left) != 3 {
		t.Errorf("bin has %q, want two programs and the file that names them", left)
	}
}

func TestProgramOfTheUser(t *testing.T) {
	e := testEngine(t, testutil.LlamaOld)
	if _, err := e.program(t.Context(), false, func(Progress) {}); err == nil || !strings.Contains(err.Error(), "too old") {
		t.Errorf("an old program: %v", err)
	}
	writeFiles(t, os.Getenv("MUXON_HOME"), map[string][]byte{"config.toml": []byte("[llamacpp]\npath = \"/no/zorp\"\n")})
	if _, err := e.program(t.Context(), false, func(Progress) {}); err == nil || !strings.Contains(err.Error(), "[llamacpp] path") {
		t.Errorf("a program that is missing: %v", err)
	}
}

func TestUnpack(t *testing.T) {
	tests := []struct {
		name    string
		entries []tar.Header
		ok      bool
	}{
		{"a library with a link", []tar.Header{{Name: "lib/zorp.so.1"}, {Name: "lib/zorp.so", Linkname: "zorp.so.1", Typeflag: tar.TypeSymlink}}, true},
		{"a file above", []tar.Header{{Name: "../evil"}}, false},
		{"a whole path", []tar.Header{{Name: "/evil"}}, false},
		{"a link above", []tar.Header{{Name: "lib/zorp", Linkname: "../../evil", Typeflag: tar.TypeSymlink}}, false},
		{"a link to a whole path", []tar.Header{{Name: "zorp", Linkname: "/etc/passwd", Typeflag: tar.TypeSymlink}}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var out bytes.Buffer
			packed := gzip.NewWriter(&out)
			archive := tar.NewWriter(packed)
			for _, h := range tt.entries {
				if h.Typeflag == 0 {
					h.Typeflag, h.Size = tar.TypeReg, 4
				}
				h.Mode = 0o644
				err := archive.WriteHeader(&h)
				if err == nil && h.Size > 0 {
					_, err = fmt.Fprint(archive, "zorp")
				}
				if err != nil {
					t.Fatal(err)
				}
			}
			if err := archive.Close(); err != nil {
				t.Fatal(err)
			}
			if err := packed.Close(); err != nil {
				t.Fatal(err)
			}
			dir := t.TempDir()
			into := filepath.Join(dir, "a", "b")
			writeFiles(t, dir, map[string][]byte{"x.tar.gz": out.Bytes(), "a/b/.keep": nil})
			err := unpack(filepath.Join(dir, "x.tar.gz"), into)
			if (err == nil) != tt.ok {
				if runtime.GOOS == "windows" && tt.ok {
					t.Skip("this user may not make links: ", err)
				}
				t.Errorf("unpack = %v, want success %t", err, tt.ok)
			}
			if tt.ok {
				if got, err := os.ReadFile(filepath.Join(into, "lib", "zorp.so")); err != nil || string(got) != "zorp" {
					t.Errorf("the link has %q, %v", got, err)
				}
			}
			if found, _ := filepath.Glob(filepath.Join(dir, "*evil*")); len(found) > 0 {
				t.Errorf("it wrote outside of its folder: %q", found)
			}
		})
	}
	t.Run("zip", func(t *testing.T) {
		var out bytes.Buffer
		archive := zip.NewWriter(&out)
		if _, err := archive.Create("../evil"); err != nil {
			t.Fatal(err)
		}
		if err := archive.Close(); err != nil {
			t.Fatal(err)
		}
		dir := t.TempDir()
		writeFiles(t, dir, map[string][]byte{"x.zip": out.Bytes(), "a/.keep": nil})
		if err := unpack(filepath.Join(dir, "x.zip"), filepath.Join(dir, "a")); err == nil {
			t.Error("a file above the folder was unpacked")
		}
	})
}
