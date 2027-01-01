package llamacpp

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestResolve(t *testing.T) {
	model := testutil.ModelFile(1, nil)
	hub := testutil.NewModelHub(t, map[string][]byte{
		"ada/zorp-GGUF/zorp-Q4_K_M.gguf": model, "ada/zorp-GGUF/zorp-Q8_0.gguf": append(slices.Clone(model), 0), "ada/zorp-GGUF/README.md": nil,
		"ada/big/Q2/big-Q2-00001-of-00002.gguf": model, "ada/big/Q2/big-Q2-00002-of-00002.gguf": model,
		"ada/big/Q3/big-Q3.gguf": append(slices.Clone(model), 0), "ada/plain/model.safetensors": nil,
	})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"data":[{"id":"zorp"}]}`)
	}))
	t.Cleanup(server.Close)
	folder := t.TempDir()
	writeFiles(t, folder, map[string][]byte{"a b.gguf": model})
	file := filepath.Join(folder, "a b.gguf")
	at := func(path string) string { return hub.URL + "/" + path }
	tests := []struct {
		in   string
		want string
	}{
		{file, "path " + file},
		{`"` + file + `"`, "path " + file},
		{folder, "path " + folder},
		{"file:///" + strings.TrimPrefix(filepath.ToSlash((&url.URL{Path: file}).Path), "/"), "path " + file},
		{filepath.Join(folder, "none.gguf"), "error there is no file or folder"},
		{"", "error name a link"},
		{"ftp://zorp.example/x.gguf", "error can't open ftp links"},
		{"https://ada:secret@zorp.example/x.gguf", "error must not contain a login"},
		{server.URL, "address " + server.URL + "/v1"},
		{server.URL + "/v1/", "address " + server.URL + "/v1"},
		{strings.TrimPrefix(server.URL, "http://"), "address " + server.URL + "/v1"},
		{hub.URL, "error no model server answers"},
		{"ada/zorp-GGUF:q8_0", "download zorp-Q8_0 1 " + filepath.Join("ada", "zorp-GGUF")},
		{at("ada/zorp-GGUF/blob/main/zorp-Q4_K_M.gguf"), "download zorp-Q4_K_M 1 " + filepath.Join("ada", "zorp-GGUF")},
		{at("ada/zorp-GGUF/resolve/main/zorp-Q4_K_M.gguf?download=true"), "download zorp-Q4_K_M 1 " + filepath.Join("ada", "zorp-GGUF")},
		{at("ada/zorp-GGUF?show_file_info=zorp-Q8_0.gguf"), "download zorp-Q8_0 1 " + filepath.Join("ada", "zorp-GGUF")},
		{at("ada/big/tree/main/Q2"), "download big-Q2 2 " + filepath.Join("ada", "big")},
		{"ada/zorp-GGUF", "choose zorp-Q4_K_M zorp-Q8_0"},
		{at("ada/zorp-GGUF/tree/main"), "choose zorp-Q4_K_M zorp-Q8_0"},
		{"ada/zorp-GGUF:Q99", "choose zorp-Q4_K_M zorp-Q8_0"},
		{"ada/plain", "error no .gguf files"},
		{"ada/none", "error Repository not found"},
		{at("files/zorp.gguf"), "error Repository not found"},
		{at("a/b/zorp.gguf"), "download zorp 1 " + localFolder([]string{strings.TrimPrefix(hub.URL, "http://"), "a", "b"})},
		{at("a/b/c/d/zorp-00001-of-00003.gguf"), "download zorp 3 " + localFolder([]string{strings.TrimPrefix(hub.URL, "http://"), "a", "b", "c", "d"})},
	}
	for _, tt := range tests {
		t.Run(tt.in, func(t *testing.T) {
			found, err := newWeb().resolve(t.Context(), tt.in)
			got := "path " + found.path
			choices, choose := errors.AsType[*ChoiceError](err)
			switch {
			case choose:
				got = "choose"
				for _, c := range choices.Choices {
					got += " " + c.Name
					again, err := newWeb().resolve(t.Context(), c.Source)
					if err != nil || again.download == nil || again.download.name != c.Name {
						t.Errorf("the choice %s leads to %+v, %v", c.Source, again, err)
					}
				}
			case err != nil:
				got = "error " + err.Error()
			case found.address != "":
				got = "address " + found.address
			case found.download != nil:
				got = fmt.Sprintf("download %s %d %s", found.download.name, len(found.download.files), found.download.folder)
			}
			if part, isError := strings.CutPrefix(tt.want, "error "); isError && strings.HasPrefix(got, "error ") && strings.Contains(got, part) {
				return
			}
			if got != tt.want {
				t.Errorf("resolve = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestKeyOnlyForTheHub(t *testing.T) {
	model := testutil.ModelFile(1, nil)
	t.Setenv("HF_TOKEN", "hub-key")
	files := map[string][]byte{"ada/zorp/zorp.gguf": model}
	other := testutil.NewModelHub(t, files)
	hub := testutil.NewModelHub(t, files)
	e := testEngine(t, testutil.LlamaWorks)
	for _, source := range []string{"ada/zorp", other.URL + "/ada/zorp"} {
		if _, err := e.Add(t.Context(), source, nil); err != nil {
			t.Fatal(err)
		}
	}
	if got := hub.Keys(); len(got) == 0 || slices.ContainsFunc(got, func(key string) bool { return key != "Bearer hub-key" }) {
		t.Errorf("the hub got the keys %q", got)
	}
	if got := other.Keys(); slices.ContainsFunc(got, func(key string) bool { return key != "" }) {
		t.Errorf("another site got the keys %q", got)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("MUXON_HOME"), "llamacpp", "models", "ada", "zorp", "zorp.gguf")); err != nil {
		t.Error(err)
	}
}
