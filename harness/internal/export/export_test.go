package export

import (
	"archive/zip"
	"bytes"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
)

func folder(t *testing.T, files map[string]string) *preview.Server {
	t.Helper()
	root := t.TempDir()
	for name, content := range files {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	server := preview.New(root, nil)
	t.Cleanup(func() {
		if err := server.Close(); err != nil {
			t.Error(err)
		}
	})
	return server
}

func TestPDFHasEveryPage(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	server := folder(t, map[string]string{
		"long.md":   "# Zorp\n\n" + strings.Repeat("A line of the zorp plan.\n\n", 200),
		"page.html": "<style>@page{size:200px 200px}div{break-after:page}</style><div>1</div><div>2</div><p>3",
		"note.quux": "just words",
	})
	for name, least := range map[string]int{"long.md": 4, "page.html": 3, "note.quux": 1} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			content, err := File(t.Context(), server, name, PDF, browser.Options{})
			if err != nil {
				t.Fatal(err)
			}
			pages := len(regexp.MustCompile(`/Type\s*/Page\b`).FindAll(content, -1))
			if !bytes.HasPrefix(content, []byte("%PDF-")) || pages < least {
				t.Errorf("the file starts with %q and has %d pages, want %d or more", content[:min(8, len(content))], pages, least)
			}
		})
	}
}

func TestWord(t *testing.T) {
	server := folder(t, map[string]string{"plan.md": "# Zorp\n\nThe **quux** plan.", "code.zorp": "a := `x` ``` b\n  indented"})
	for name, words := range map[string][]string{"plan.md": {"Zorp", "quux"}, "code.zorp": {"a := `x` ``` b", "  indented"}} {
		content, err := File(t.Context(), server, name, Word, browser.Options{})
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		archive, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		text, err := archive.Open("word/document.xml")
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		body, err := io.ReadAll(text)
		if err != nil {
			t.Error(err)
		}
		for _, word := range words {
			if !strings.Contains(string(body), word) {
				t.Errorf("%s: %q is not in the Word file", name, word)
			}
		}
	}
}

func TestWhatCantBeExportedSaysSo(t *testing.T) {
	server := folder(t, map[string]string{"page.html": "<p>", "zorp.bin": "\x00\x01"})
	for name, want := range map[string]string{"page.html": "to PDF, but not to Word", "zorp.bin": "can't show what is in it", "gone.md": "does not exist"} {
		if _, err := File(t.Context(), server, name, Word, browser.Options{}); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("File(%q) = %v, want %q", name, err, want)
		}
	}
	if _, err := FormatOf("a.zorp"); err == nil {
		t.Error("an unknown extension is a format")
	}
	if got, err := FormatOf("a/B.DOCX"); err != nil || got != Word {
		t.Errorf("FormatOf() = %q, %v", got, err)
	}
}
