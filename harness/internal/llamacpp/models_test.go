package llamacpp

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func TestParseMetadata(t *testing.T) {
	whole := testutil.ModelFile(4096, map[string]string{"tokenizer.chat_template": "{% if tools %}", "general.type": "model"})
	tests := []struct {
		name string
		file []byte
		want metadata
		err  bool
	}{
		{name: "whole", file: whole, want: metadata{architecture: "zorp", kind: "model", context: 4096, tools: true}},
		{name: "without tools", file: testutil.ModelFile(8, nil), want: metadata{architecture: "zorp", context: 8}},
		{name: "cut off", file: whole[:len(whole)-6], want: metadata{architecture: "zorp", kind: "model", tools: true}},
		{name: "only the start", file: []byte("GGUF")},
		{name: "a huge length", file: append([]byte("GGUF\x03\x00\x00\x00"), bytes.Repeat([]byte{0xff}, 40)...)},
		{name: "a page", file: []byte("<html>"), err: true},
		{name: "empty", err: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, err := parseMetadata(bytes.NewReader(tt.file))
			if (err != nil) != tt.err || got != tt.want {
				t.Errorf("parseMetadata = %+v, %v; want %+v", got, err, tt.want)
			}
		})
	}
}

func TestBundles(t *testing.T) {
	tests := []struct {
		name  string
		files []string
		want  []string
	}{
		{"one", []string{"zorp-Q4_K_M.gguf"}, []string{"zorp-Q4_K_M (1)"}},
		{"parts", []string{"big-00002-of-00003.gguf", "big-00001-of-00003.gguf", "big-00003-of-00003.gguf"}, []string{"big (3)"}},
		{"the same parts in two folders", []string{"a/big-00001-of-00001.gguf", "b/big-00001-of-00001.gguf"}, []string{"big (1)", "big (1)"}},
		{
			"a file for pictures",
			[]string{"zorp-Q9_X.gguf", "zorp-IQ1_S.gguf", "mmproj-F16.gguf", "mmproj-BF16.gguf"},
			[]string{"zorp-IQ1_S (1) mmproj-F16.gguf", "zorp-Q9_X (1) mmproj-F16.gguf"},
		},
		{"pictures for one of two", []string{"zorp-Q4.gguf", "blip-Q4.gguf", "zorp-mmproj-f16.gguf"}, []string{"blip-Q4 (1)", "zorp-Q4 (1) zorp-mmproj-f16.gguf"}},
		{"pictures for nobody knows whom", []string{"zorp-Q4.gguf", "blip-Q4.gguf", "mmproj.gguf"}, []string{"blip-Q4 (1)", "zorp-Q4 (1)"}},
		{"helpers", []string{"zorp.gguf", "mtp-zorp.gguf", "imatrix_zorp.gguf"}, []string{"zorp (1)"}},
		{"a name for a title", []string{"zorp [new]*.gguf"}, []string{"zorp (new)_ (1)"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var files []file
			for _, path := range tt.files {
				files = append(files, file{path: path})
			}
			var got []string
			for _, b := range bundles(files, func(f file) kind { return kindOfName(f.path) }) {
				text := fmt.Sprintf("%s (%d)", b.name, len(b.files))
				if b.projector != nil {
					text += " " + b.projector.path
				}
				got = append(got, text)
			}
			if !slices.Equal(got, tt.want) {
				t.Errorf("bundles = %q, want %q", got, tt.want)
			}
		})
	}
}

func TestInventory(t *testing.T) {
	e := testEngine(t, testutil.LlamaWorks)
	mine := t.TempDir()
	model := testutil.ModelFile(100_000, map[string]string{"tokenizer.chat_template": "tools"})
	writeFiles(t, mine, map[string][]byte{
		"one/zorp.gguf": model, "two/zorp.gguf": testutil.ModelFile(500, nil), "page.gguf": []byte("<html>"), "notes.txt": nil,
		"helper.gguf": testutil.ModelFile(1, map[string]string{"general.type": "adapter"}),
	})
	writeFiles(t, os.Getenv("MUXON_HOME"), map[string][]byte{"catalog.json": []byte(`{"models":[
		{"id":"x","provider":"llamacpp","model":"two/zorp","capabilities":{"context_window":9000}},
		{"id":"y","provider":"llamacpp","model":"zorp","capabilities":{"context_window":64000}}]}`)})
	if _, err := e.Add(t.Context(), mine, nil); err != nil {
		t.Fatal(err)
	}
	writeFiles(t, os.Getenv("MUXON_HOME"), map[string][]byte{
		"llamacpp/models/ada/zorp/zorp.gguf": model, "llamacpp/models/ada/zorp/other.gguf.part": nil,
	})
	found, err := e.Inventory()
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, m := range found.Models {
		got = append(got, fmt.Sprintf("%s %d %t", m.Name, m.Context, m.Tools))
	}
	if want := []string{"zorp 64000 true", "one/zorp 32768 true", "two/zorp 500 false"}; !slices.Equal(got, want) {
		t.Errorf("models = %q, want %q", got, want)
	}
	if len(found.Entries) != 2 || !found.Entries[0].Downloaded || found.Entries[1].Name != mine {
		t.Fatalf("entries = %+v", found.Entries)
	}
	if err := found.Entries[1].Err; err == nil || !strings.Contains(err.Error(), "page.gguf: it is not a GGUF model file") {
		t.Errorf("the folder has a page, but its error is %v", err)
	}
	if _, err := e.Remove("one/zorp"); err == nil || !strings.Contains(err.Error(), "remove the folder: "+mine) {
		t.Errorf("remove one of a folder: %v", err)
	}
	removed, err := e.Remove("ZORP")
	if err != nil || !removed.Deleted || removed.Freed != int64(len(model)) {
		t.Errorf("remove a download: %+v, %v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(os.Getenv("MUXON_HOME"), "llamacpp", "models", "ada", "zorp", "zorp.gguf")); !os.IsNotExist(err) {
		t.Errorf("the download is still there: %v", err)
	}
	if removed, err = e.Remove(mine); err != nil || removed.Deleted {
		t.Errorf("remove a folder: %+v, %v", removed, err)
	}
	if _, err := os.Stat(filepath.Join(mine, "one", "zorp.gguf")); err != nil {
		t.Errorf("a file of the user is gone: %v", err)
	}
	if found, err := e.Inventory(); err != nil || len(found.Entries) != 0 {
		t.Errorf("after removing everything: %+v, %v", found, err)
	}
	if _, err := e.Remove("zorp"); err == nil {
		t.Error("removing what is not there worked")
	}
}
