package preview

import (
	"net/http"
	"strings"
	"testing"
)

const pixel = "\x89PNG\r\n\x1a\n\x00\x00\x00\rIHDR"

func TestEveryFileHasAKindAndAPage(t *testing.T) {
	files := map[string]string{
		"zorp.html": simplePage, "zorp.md": "# Zorp", "zorp.zorp": "\x00\x01\x02zorp", "zorp.pdf": "%PDF-1.7\n", "zorp": "plain words",
		"zorp.ts": "export const zorp = 1 < 2", "zorp.quux": "a: 1\n", "zorp.png": pixel, "nameless": pixel, "zorp.svg": "<svg xmlns='http://www.w3.org/2000/svg'/>",
		"zorp.wav": "RIFF\x00\x00\x00\x00WAVEfmt ", "zorp.rtf": `{\rtf1 zorp}`, "empty.txt": "", "zorp.vue": "<!doctype html><p>", "wide.txt": "\xff\xfeh\x00i\x00", "old.txt": "caf\xe9",
	}
	_, server := workspace(t, files)
	for name, want := range map[string]struct {
		kind Kind
		text string
	}{
		"zorp.html": {HTML, "<title>Page</title>"},
		"zorp.md":   {Markdown, `<h1 id="zorp">Zorp</h1>`},
		"zorp.zorp": {Other, "7 bytes. A page can't show files of this type"},
		"zorp.pdf":  {PDF, "Open it in its own program"},
		"zorp":      {Text, "<pre>\nplain words</pre>"},
		"zorp.ts":   {Text, "zorp = 1 &lt; 2"},
		"zorp.quux": {Text, "a: 1"},
		"zorp.png":  {Picture, `<img src="./zorp.png?raw"`},
		"nameless":  {Picture, `<img src="./nameless?raw"`},
		"zorp.svg":  {Picture, `<img src="./zorp.svg?raw"`},
		"zorp.wav":  {Media, `<video src="./zorp.wav?raw"`},
		"zorp.rtf":  {Other, "Open it in its own program"},
		"empty.txt": {Text, "This file is empty"},
		"wide.txt":  {Text, "<pre>\nhi</pre>"},
		"old.txt":   {Text, "<pre>\ncafé</pre>"},
	} {
		file, err := server.File(name)
		if err != nil || file.Kind != want.kind || file.Name != name || file.Size != int64(len(files[name])) || file.Modified.IsZero() {
			t.Errorf("File(%q) = %+v, %v, want the kind %s", name, file, err, want.kind)
			continue
		}
		got := get(t, open(t, server, name)+"files/"+name)
		if got.status != http.StatusOK || !strings.Contains(got.body, want.text) {
			t.Errorf("the page of %s: %d\n%s\nwant %q", name, got.status, got.body, want.text)
		}
		if !strings.Contains(got.body, "/page.js") || !strings.HasPrefix(got.header.Get("Content-Security-Policy"), "sandbox ") {
			t.Errorf("the page of %s has not the limits of the others", name)
		}
	}
}

func TestAPictureIsServedAsItIs(t *testing.T) {
	_, server := workspace(t, map[string]string{"zorp.png": pixel})
	address := open(t, server, "zorp.png")
	if got := get(t, address+"files/zorp.png?raw"); got.body != pixel || got.header.Get("Content-Type") != "image/png" {
		t.Errorf("the picture = %q %q", got.header.Get("Content-Type"), got.body)
	}
}

func TestTextThatIsTooLargeSaysSo(t *testing.T) {
	_, server := workspace(t, map[string]string{"zorp.txt": strings.Repeat("zorp ", maxText/5+1)})
	if got := get(t, open(t, server, "zorp.txt")+"files/zorp.txt"); !strings.Contains(got.body, "only up to 8.4 MB") {
		t.Errorf("the page of a large text: %d %.300s", got.status, got.body)
	}
}

func TestServersShareOneAddress(t *testing.T) {
	_, one := workspace(t, map[string]string{"index.html": simplePage})
	_, two := workspace(t, map[string]string{"index.html": simplePage})
	first, second := open(t, one, "."), open(t, two, ".")
	host := func(address string) string { return strings.Split(address, "/")[2] }
	if host(first) != host(second) || first == second {
		t.Errorf("two servers show %s and %s, want two pages at one address", first, second)
	}
	if err := one.Close(); err != nil {
		t.Fatal(err)
	}
	if got := get(t, first); got.status != http.StatusNotFound || got.body != "" {
		t.Errorf("a page of the closed server: %d %q", got.status, got.body)
	}
	if got := get(t, second); got.status != http.StatusOK {
		t.Errorf("a page of the other server: %d", got.status)
	}
	if err := two.Close(); err != nil {
		t.Fatal(err)
	}
	if shared.server != nil {
		t.Error("the program still listens after the last page")
	}
}
