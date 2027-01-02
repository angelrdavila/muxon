package impl

import (
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

func TestHTMLText(t *testing.T) {
	t.Parallel()
	const at = "https://docs.example/guide/start?x=1"
	tests := []struct{ name, html, want string }{
		{"headings and paragraphs", "<h1>One  <em>two</em></h1><p>a\n b<p>c<h3>Three</h3>d", "# One two\n\na b\n\nc\n\n### Three\n\nd"},
		{"line breaks", "a<br>b<br><br>c<hr>d", "a\nb\n\nc\n\n---\n\nd"},
		{"no space is added or lost in a line", "<b>a</b>b <i> c </i><span>d</span>e", "ab c de"},
		{"lists", "<ul><li>a<li><p>b</p><ul><li>c<li>d</ul><li>e</ul>f", "- a\n- b\n\n  - c\n  - d\n- e\n\nf"},
		{"numbered list", `<ol start=3><li>a<li>b<ul><li>c</ul><li value=9>d<li>e</ol>`, "3. a\n4. b\n   - c\n9. d\n10. e"},
		{"definitions", "<dl><dt>a<dd>b<dt>c<dd>d</dl>", "a\n  b\nc\n  d"},
		{"quote", "<blockquote><p>a<p>b</blockquote>c", "> a\n>\n> b\n\nc"},
		{"code", "see <code>x  y</code>, <kbd>q</kbd><pre>\n<span>if</span> a {\n\n\tb\n}\n</pre>end", "see `x y`, `q`\n\n```\nif a {\n\n\tb\n}\n```\n\nend"},
		{"code with lines as blocks", "<pre><code><div>a</div><div>  b</div></code></pre>", "```\na\n  b\n```"},
		{"code with a fence in it", "<pre>```\na\n```</pre>", "````\n```\na\n```\n````"},
		{"code in a list", "<ul><li>a<pre>b\nc</pre></ul>", "- a\n\n  ```\n  b\n  c\n  ```"},
		{"table", "<table><caption>T</caption><thead><tr><th>a<th>b|c</thead><tr><td><p>1</p><p>2</p><td><a href=/z>3</a></table>", "T\n| a | b\\|c |\n| --- | --- |\n| 1 2 | [3](https://docs.example/z) |"},
		{"table with a wide cell", "<table><tr><td colspan=2>a<td>b<tr><td>c<td>d<td>e</table>", "| a |  | b |\n| c | d | e |"},
		{"table for the layout", "<table><tr><td>1.<td><table><tr><td>a<td>b</table><tr><td><pre>c</pre></table>", "1.\n\n| a | b |\n\n```\nc\n```"},
		{
			"links", `<a href="../a b?q=1#f">x</a>, <a href="//other.example">y</a>, <a href="mailto:a@b.example">m</a>`,
			"[x](https://docs.example/a%20b?q=1#f), [y](https://other.example), [m](mailto:a@b.example)",
		},
		{"links that lead nowhere", `<a href="#top">x</a> <a href="javascript:void(0)">y</a> <a href=" data:text/html,z ">z</a> <a>w</a> <a href="http://%zz">v</a>`, "x y z w v"},
		{
			"links without text", `<a href=/a><img alt="Logo of  Zorp"></a> <a href=/b aria-label=Menu><svg><title>no</title></svg></a> <a href=/c></a>`,
			"[[image: Logo of Zorp]](https://docs.example/a) [Menu](https://docs.example/b) [link](https://docs.example/c)",
		},
		{"link around a card", `<a href=/card><h2>Title</h2><p>Text</p></a>after`, "## Title\n\nText\n\n<https://docs.example/card>\nafter"},
		{"base", `<base href="/v2/"><a href="x">x</a>`, "[x](https://docs.example/v2/x)"},
		{"not shown", "a<script>b</script><style>c</style><template>d</template><svg><text>e</text></svg><!-- f -->g", "ag"},
		{"without scripts", "<noscript><p>Turn it on</p></noscript>", "Turn it on"},
		{"frames", `<iframe src="/f">x</iframe><iframe srcdoc="y"></iframe>`, "[frame](https://docs.example/f)"},
		{"sends the reader on", `<meta http-equiv=Refresh content="0; URL='/new'">moved`, "The page sends its reader on to https://docs.example/new\n\nmoved"},
		{"elements nobody knows", "<zorp>a</zorp><x-card>b</x-card><x-card>c</x-card>", "a b c"},
		{"entities", "&lt;b&gt; &amp;amp; &#x41;&nbsp;b &zorp;", "<b> &amp; A b &zorp;"},
		{"broken", "<p>a<b>b<p>c</i></b></p></div><ul><li>d<a href=/x>e<li>f", "ab\n\nc\n\n- d[e](https://docs.example/x)\n- [f](https://docs.example/x)"},
		{"cut off in a tag", "<p>a<p>b<a href=\"/x", "a\n\nb"},
		{"nothing", "", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if diff := cmp.Diff(tt.want, htmlText(tt.html, at, 1<<20).text); diff != "" {
				t.Errorf("htmlText(%q) (-want +got):\n%s", tt.html, diff)
			}
		})
	}
}

func TestHTMLTextTitleAndScripts(t *testing.T) {
	t.Parallel()
	page := htmlText("<title> A\n title </title><svg><title>icon</title></svg><title>b</title><script type='application/ld+json'>{}</script>x", "https://a.example", 100)
	if page.title != "A title" || page.scripted || page.text != "x" {
		t.Errorf("page = %+v", page)
	}
	for _, tag := range []string{"<script>", "<script src=a>", "<script type=module>", "<script type='text/javascript'>"} {
		if !htmlText(tag+"</script>", "https://a.example", 100).scripted {
			t.Errorf("%s is not taken for a script", tag)
		}
	}
}

func TestHTMLTextOfHugeAndNestedPages(t *testing.T) {
	const size = fetchMaxDownload
	repeat := func(s string) string { return strings.Repeat(s, size/len(s)) }
	for name, document := range map[string]string{
		"deep":          "<title>t</title>" + repeat("<div>a"),
		"formatting":    repeat("<b><i>a"),
		"open links":    repeat("<a href=x>a"),
		"tables":        repeat("<table><tr><td>a"),
		"closed tables": repeat("<table><tr><td colspan=99>a</table>"),
		"lists":         strings.Repeat("<ul><li>", 200) + repeat("a<br>"),
		"long base":     "<base href='https://a.example/" + strings.Repeat("a", 1<<20) + "/'>" + repeat("<a href=x>a</a>"),
		"mismatched":    repeat("<p><table><b></p></i>a"),
		"attributes":    "<p " + repeat("a=b ") + ">a",
		"text":          repeat("word "),
		"brackets":      repeat("<"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			started := time.Now()
			page := htmlText(document, "https://a.example", size)
			took := time.Since(started)
			t.Logf("%s: %d bytes of text, notes %q, %s", name, len(page.text), page.notes, took)
			if took > 20*time.Second {
				t.Errorf("took %s", took)
			}
			if len(page.text) > size+4096 || !strings.Contains(page.text, "a") && name != "text" && name != "brackets" {
				t.Errorf("%d bytes of text", len(page.text))
			}
		})
	}
}
