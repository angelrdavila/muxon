package preview

import (
	"net/http"
	"strings"
	"testing"
)

const zorpNotes = "# Zorp ünd Quux\n\n| Name | Value |\n|---|---|\n| ink | `#123` |\n\n<details>more</details>\n\n![a picture](img/a.svg) and [the rest](more/rest.markdown)\n"

func TestMarkdownIsShownAsAPage(t *testing.T) {
	for _, name := range []string{"DESIGN.md", "docs/notes.MARKDOWN"} {
		t.Run(name, func(t *testing.T) {
			root, server := workspace(t, map[string]string{name: zorpNotes})
			page := browse(t, open(t, server, name))
			shown := get(t, page.start)
			if kind := shown.header.Get("Content-Type"); shown.status != http.StatusOK || kind != "text/html; charset=utf-8" {
				t.Fatalf("the page is %d, %s", shown.status, kind)
			}
			for _, want := range []string{
				">Zorp ünd Quux</h1>", "<td>ink</td>", "<code>#123</code>", "<details>more</details>", `<img src="img/a.svg"`, `<a href="more/rest.markdown">`, "page.js", "<title>",
			} {
				if !strings.Contains(shown.body, want) {
					t.Errorf("the page does not have %q:\n%s", want, shown.body)
				}
			}
			if policy := shown.header.Get("Content-Security-Policy"); !strings.Contains(policy, "sandbox "+sandbox) {
				t.Errorf("the page has the policy %q", policy)
			}
			if page.hasToLoad() {
				t.Error("the page loads again without a change")
			}
			write(t, root, name, "# Changed quux\n")
			if !page.hasToLoad() || !strings.Contains(page.load().body, ">Changed quux</h1>") {
				t.Error("the page does not follow a change")
			}
		})
	}
}

func TestMarkdownBesideAPage(t *testing.T) {
	_, server := workspace(t, map[string]string{"index.html": simplePage, "notes.md": zorpNotes})
	address := open(t, server, "index.html") + "files/notes.md"
	if text := get(t, address); text.body != zorpNotes || !strings.HasPrefix(text.header.Get("Content-Type"), "text/markdown") {
		t.Errorf("a script gets %s:\n%s", text.header.Get("Content-Type"), text.body)
	}
	followed := ask(t, http.MethodGet, address, func(r *http.Request) { r.Header.Set("Sec-Fetch-Dest", "iframe") })
	if !strings.Contains(followed.body, ">Zorp ünd Quux</h1>") {
		t.Errorf("a link leads to:\n%s", followed.body)
	}
}

func TestMarkdownByName(t *testing.T) {
	for name, want := range map[string]bool{
		"DESIGN.md": true, "a/b.MD": true, "a.markdown": true, "a.html": false, "md": false, "a.md/index.html": false, "a.zorp": false, "": false,
	} {
		if got := isMarkdown(typeByName(name)); got != want {
			t.Errorf("%q is Markdown = %t, want %t", name, got, want)
		}
	}
}
