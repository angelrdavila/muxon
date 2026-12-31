package docx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"
)

// zorpPicture returns a PNG of a size.
func zorpPicture(t *testing.T, width, height int) []byte {
	t.Helper()
	var out bytes.Buffer
	if err := png.Encode(&out, image.NewGray(image.Rect(0, 0, width, height))); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// document returns the document of a text. It has the picture zorp.png.
func document(t *testing.T, markdown string) []byte {
	t.Helper()
	picture := zorpPicture(t, 40, 20)
	var out bytes.Buffer
	err := Write(&out, []byte(markdown), Options{Title: "Zorp & quux", Image: func(name string) ([]byte, error) {
		if name != "zorp.png" && name != "img/my zorp.png" {
			return nil, errors.New("no such picture")
		}
		return picture, nil
	}})
	if err != nil {
		t.Fatalf("Write(%q): %v", markdown, err)
	}
	return out.Bytes()
}

func read(t *testing.T, document []byte) string {
	t.Helper()
	text, err := Markdown(bytes.NewReader(document), int64(len(document)))
	if err != nil {
		t.Fatalf("Markdown: %v", err)
	}
	return text
}

func TestRoundTrip(t *testing.T) {
	for _, test := range []struct{ name, text, want string }{
		{"nothing", "", ""},
		{"headings", "# Zorp\n\n## Quux\n\n### Three\n\n#### Four\n\n##### Five\n\n###### Six #1", "# Zorp\n\n## Quux\n\n### Three\n\n#### Four\n\n##### Five\n\n###### Six \\#1\n"},
		{"paragraphs", "Zorp one\nand more.\n\nQuux two.", "Zorp one and more.\n\nQuux two.\n"},
		{"looks", "**Zorp** and *quux* and ~~flib~~ and `code()` and ***both*** here", "**Zorp** and _quux_ and ~~flib~~ and `code()` and **_both_** here\n"},
		{"looks in looks", "**zorp *quux* flib** and *a **b** ~~c~~*", "**zorp _quux_ flib** and _a **b** ~~c~~_\n"},
		{"looks in a word", "zor**pqu**ux and f*li*b", "zor**pqu**ux and f*li*b\n"},
		{"code with backticks", "Say ``a`b`` and `` `c` ``", "Say ``a`b`` and `` `c` ``\n"},
		{"code block", "```go\nfunc zorp() {\n\tif a  <  b {\n\n\t}\n}\n```", "```\nfunc zorp() {\n\tif a  <  b {\n\n\t}\n}\n```\n"},
		{"two code blocks", "```\nzorp\n```\n\n    quux\n    flib", "```\nzorp\n```\n\n```\nquux\nflib\n```\n"},
		{"code block with a fence", "````\n```\nzorp\n```\n````", "````\n```\nzorp\n```\n````\n"},
		{"links", "[Zorp](https://zorp.example/a?b=1&c=2) <mailto:zorp@quux.example> and https://quux.example/x_y", "[Zorp](https://zorp.example/a?b=1&c=2) [mailto:zorp@quux.example](mailto:zorp@quux.example) and [https://quux.example/x_y](https://quux.example/x_y)\n"},
		{"links to elsewhere", "[Zorp](notes/zorp.md), [quux](javascript:alert(1)) and [flib](#part)", "Zorp, quux and flib\n"},
		{"link with a look", "**[zorp](https://zorp.example)** [*quux* flib](https://zorp.example/b)", "[**zorp**](https://zorp.example) [_quux_ flib](https://zorp.example/b)\n"},
		{"bullets", "- zorp\n- quux\n  - flib\n    - grault\n- end", "- zorp\n- quux\n  - flib\n    - grault\n- end\n"},
		{"numbers", "3. zorp\n4. quux\n   1. flib\n   2. grault\n5. end", "3. zorp\n4. quux\n   1. flib\n   2. grault\n5. end\n"},
		{"two numbered lists", "1. zorp\n2. quux\n\nflib\n\n1. zorp\n2. quux", "1. zorp\n2. quux\n\nflib\n\n1. zorp\n2. quux\n"},
		{"numbered lists together", "1. zorp\n2. quux\n\n1) flib", "1. zorp\n2. quux\n\n1) flib\n"},
		{"numbers and bullets", "1. zorp\n   - quux\n2. flib", "1. zorp\n   - quux\n2. flib\n"},
		{"numbers below an item", "- zorp\n\n  3. quux\n- flib", "- zorp\n\n  3. quux\n\n- flib\n"},
		{"an empty item below an item", "- zorp\n\n  -\n  - quux", "- zorp\n\n  - \n  - quux\n"},
		{"items with more", "- zorp\n\n  quux\n\n  ```\n  code\n  ```\n- flib\n\n  > said", "- zorp\n\n  quux\n\n  ```\n  code\n  ```\n\n- flib\n\n  > said\n"},
		{"a long number", "20261231. zorp", "20261231\\.\tzorp\n"},
		{"tasks", "- [ ] zorp\n- [x] quux\n  - [ ] flib\n- plain", "- [ ] zorp\n- [x] quux\n  - [ ] flib\n- plain\n"},
		{"numbered tasks", "1. [ ] zorp\n2. [x] quux", "1. [ ] zorp\n2. [x] quux\n"},
		{"code in items", "- `zorp`\n- `quux` and more", "- `zorp`\n- `quux` and more\n"},
		{"quotes", "> zorp\n>\n> quux\n>> flib\n>\n> end", "> zorp\n>\n> quux\n>\n> > flib\n>\n> end\n"},
		{"in quotes", "> # Zorp\n>\n> - quux\n>   - flib\n> - end\n>\n> ```\n> code\n> ```\n>\n> 1. one\n> 2. two", "> # Zorp\n>\n> - quux\n>   - flib\n> - end\n>\n> ```\n> code\n> ```\n>\n> 1. one\n> 2. two\n"},
		{"quotes after items", "- zorp\n  - quux\n\n> flib\n>\n> > grault\n\n1. one\n\n> > two", "- zorp\n  - quux\n\n> flib\n>\n> > grault\n\n1. one\n\n> > two\n"},
		{"table", "| Zorp | Quux | Flib | Grault |\n|---|:--|:-:|--:|\n| a | b | c | 1 |\n| **d** | `e\\|f` | g\\|h | |", "| Zorp | Quux | Flib | Grault |\n| --- | :-- | :-: | --: |\n| a | b | c | 1 |\n| **d** | `e\\|f` | g\\|h |  |\n"},
		{"table with breaks", "| Zorp |\n|---|\n| a<br>b |", "| Zorp |\n| --- |\n| a<br>b |\n"},
		{"two tables", "| Zorp |\n|---|\n| a |\n\n| Quux |\n|---|\n| b |", "| Zorp |\n| --- |\n| a |\n\n| Quux |\n| --- |\n| b |\n"},
		{"table in an item", "- zorp\n\n  | Quux |\n  |---|\n  | b |\n\n- end", "- zorp\n\n  | Quux |\n  | --- |\n  | b |\n\n- end\n"},
		{"rule", "zorp\n\n---\n\nquux", "zorp\n\n---\n\nquux\n"},
		{"breaks", "zorp  \nquux\\\nflib", "zorp\\\nquux\\\nflib\n"},
		{"pictures", "![A zorp](zorp.png) and ![](img/my%20zorp.png)", "_\\[picture: A zorp\\]_ and _\\[picture\\]_\n"},
		{"pictures that are missing", "![A quux](quux.png) and ![](img/flib.png)", "A quux and flib.png\n"},
		{"html", "Press <kbd>Q</kbd><br>or say `<path>` <path> <!-- quux -->\n\n<p align=\"center\"><img src=\"zorp.png\" alt=\"Zorp\"></p>\n\n<details>\n<summary>More &amp; more</summary>\n\nflib\n\n</details>", "Press Q\\\nor say `<path>` \\<path>\n\n_\\[picture: Zorp\\]_\n\nMore & more\n\nflib\n"},
		{"characters", `\*zorp\* \_quux\_ snake_case a \< b &amp; c &copy; 1\. \# [flib] ~x~ \` + "`", `\*zorp\* \_quux\_ snake_case a \< b & c © 1. # \[flib\] ~~x~~ ` + "\\`\n"},
		{"starts of lines", "\\- zorp\n\n\\+ quux\n\n1\\. flib\n\n\\# grault\n\n\\> said\n\nzorp\\\n\\===\\\n\\---", "\\- zorp\n\n\\+ quux\n\n1\\. flib\n\n\\# grault\n\n\\> said\n\nzorp\\\n\\===\\\n\\---\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := read(t, document(t, test.text)); got != test.want {
				t.Errorf("the text\n%s\ncomes back as\n%s\nwant\n%s", test.text, got, test.want)
			}
		})
	}
}

// everything has every kind of block and look.
const everything = `# Zorp report

Some **bold**, *italic*, ***both***, ~~gone~~, ` + "`code`" + ` and a [link](https://zorp.example/a?b=1&c=2).
A line that goes on, and one that\
ends here.

## Quux *section*

- one
- two
  - deeper
    1. deepest
    2. next
- [ ] to do
- [x] done

7. seven
8. eight

   more of eight

   ` + "```" + `
   code	in eight
   ` + "```" + `

> A quote with **bold**.
>
> - a list in it
>
>> A quote in a quote.
>
> ` + "```" + `
> code  in a quote
> ` + "```" + `

` + "```go" + `
func zorp() {
	return "<quux> & more"
}
` + "```" + `

    more code

| Name | Middle | Right |
|:-----|:------:|------:|
| ink  | ![A zorp](zorp.png) | 12 |
| a much longer text that needs some more room | ` + "`a\\|b`" + ` | **3** |

---

![A zorp](zorp.png)

<details><summary>HTML</summary>text</details>

#### Four

##### Five

###### Six
`

// parts returns the files in a document.
func parts(t *testing.T, content []byte) map[string]string {
	t.Helper()
	files, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		t.Fatal(err)
	}
	found := map[string]string{}
	for _, file := range files.File {
		opened, err := file.Open()
		if err != nil {
			t.Fatal(err)
		}
		text, err := io.ReadAll(opened)
		if err != nil {
			t.Fatal(err)
		}
		opened.Close()
		found[file.Name] = string(text)
	}
	return found
}

// checkXML checks that a part is XML, and that what it leads to is there.
func checkXML(t *testing.T, name, content string) {
	t.Helper()
	decoder := xml.NewDecoder(strings.NewReader(content))
	for {
		_, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			return
		}
		if err != nil {
			t.Fatalf("%s is not XML: %v\n%s", name, err, content)
		}
	}
}

func TestEveryPartIsXML(t *testing.T) {
	for name, text := range map[string]string{
		"everything": everything,
		"empty":      "",
		"hostile": "# <w:p> & \"zorp\" ]]>\n\n\x00\x01\x0b\x1f\ufffe\uffff \xff\xfe &#0; &#xb; &#xffff;\n\n[a\"b](https://zorp.example/\"><w:p>) ![\"/><w:p>](zorp.png)\n\n" +
			"</w:t></w:r></w:p> <![CDATA[ quux ]]>\n\n<w:p>\n\n```\n</w:t>\x02]]>\n```\n\n| </w:tc> |\n|---|\n| \x03 |\n",
	} {
		t.Run(name, func(t *testing.T) {
			found := parts(t, document(t, text))
			for name, content := range found {
				if !strings.HasPrefix(name, "word/media/") {
					checkXML(t, name, content)
				}
			}
			for _, id := range attributesOf(found["word/document.xml"], "r:id", "r:embed") {
				if !strings.Contains(found["word/_rels/document.xml.rels"], `Id="`+id+`"`) {
					t.Errorf("the relation %s is missing", id)
				}
			}
			for _, id := range attributesOf(found["word/document.xml"], "w:pStyle w:val", "w:rStyle w:val", "w:tblStyle w:val") {
				if !strings.Contains(found["word/styles.xml"], `w:styleId="`+id+`"`) {
					t.Errorf("the style %s is missing", id)
				}
			}
			for _, id := range attributesOf(found["word/document.xml"], "w:numId w:val") {
				if !strings.Contains(found["word/numbering.xml"], `<w:num w:numId="`+id+`"`) {
					t.Errorf("the list %s is missing", id)
				}
			}
		})
	}
}

func attributesOf(content string, names ...string) []string {
	var values []string
	for _, name := range names {
		for _, rest := range strings.Split(content, name+`="`)[1:] {
			value, _, _ := strings.Cut(rest, `"`)
			values = append(values, value)
		}
	}
	return values
}

func TestSameTextSameDocument(t *testing.T) {
	if !bytes.Equal(document(t, everything), document(t, everything)) {
		t.Error("the same text gives two documents")
	}
}

func TestEverythingComesBackTwice(t *testing.T) {
	once := read(t, document(t, everything))
	if twice := read(t, document(t, strings.NewReplacer(`_\[picture: A zorp\]_`, "![A zorp](zorp.png)").Replace(once))); twice != once {
		t.Errorf("the text changes from\n%s\nto\n%s", once, twice)
	}
}

func TestTitle(t *testing.T) {
	if core := parts(t, document(t, "zorp"))["docProps/core.xml"]; !strings.Contains(core, "<dc:title>Zorp &amp; quux</dc:title>") {
		t.Errorf("the properties are %s", core)
	}
}

func TestPictureSizes(t *testing.T) {
	shades := image.NewPaletted(image.Rect(0, 0, 10, 10), color.Palette{color.Black, color.White})
	var photo, moving bytes.Buffer
	if err := errors.Join(jpeg.Encode(&photo, shades, nil), gif.Encode(&moving, shades, nil)); err != nil {
		t.Fatal(err)
	}
	const wide, high = textWidth * perTwip, textHeight * perTwip
	for _, test := range []struct {
		name, text    string
		content       []byte
		width, height int
	}{
		{"small", "![](a)", zorpPicture(t, 40, 20), 40 * perPixel, 20 * perPixel},
		{"wide", "![](a)", zorpPicture(t, 6240, 624), wide, wide / 10},
		{"high", "![](a)", zorpPicture(t, 100, 8640), high * 100 / 8640, high},
		{"in a quote", "> ![](a)", zorpPicture(t, 6240, 624), wide - step*perTwip, (wide - step*perTwip) / 10},
		{"in half a table", "| a | b |\n|---|---|\n| ![](a) | c |", zorpPicture(t, 6240, 624), (textWidth/2 - cellPadding) * perTwip, (textWidth/2 - cellPadding) * perTwip / 10},
		{"jpeg", "![](a)", photo.Bytes(), 10 * perPixel, 10 * perPixel},
		{"gif", "![](a)", moving.Bytes(), 10 * perPixel, 10 * perPixel},
	} {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			if err := Write(&out, []byte(test.text), Options{Image: func(string) ([]byte, error) { return test.content, nil }}); err != nil {
				t.Fatal(err)
			}
			want := fmt.Sprintf(`<wp:extent cx="%d" cy="%d"/>`, test.width, test.height)
			if text := parts(t, out.Bytes())["word/document.xml"]; !strings.Contains(text, want) {
				t.Errorf("the document does not have %s:\n%s", want, text)
			}
		})
	}
}

func TestPictureIsStoredOnce(t *testing.T) {
	media := 0
	for name := range parts(t, document(t, "![a](zorp.png) ![b](zorp.png)")) {
		if strings.HasPrefix(name, "word/media/") {
			media++
		}
	}
	if media != 1 {
		t.Errorf("the document has the picture %d times", media)
	}
}

func TestPicturesThatAreNotShown(t *testing.T) {
	for name, content := range map[string][]byte{"no picture": []byte("zorp"), "empty": nil, "an unknown kind": []byte("<svg/>")} {
		var out bytes.Buffer
		if err := Write(&out, []byte("![A quux](a)"), Options{Image: func(string) ([]byte, error) { return content, nil }}); err != nil {
			t.Fatal(err)
		}
		if got := read(t, out.Bytes()); got != "A quux\n" {
			t.Errorf("%s is shown as %q", name, got)
		}
	}
	var out bytes.Buffer
	if err := Write(&out, []byte("![A quux](a)"), Options{}); err != nil || read(t, out.Bytes()) != "A quux\n" {
		t.Errorf("without pictures: %v", err)
	}
}

func TestWriteReportsErrors(t *testing.T) {
	broken := errors.New("the disk is full")
	reader, writer := io.Pipe()
	reader.CloseWithError(broken)
	if err := Write(writer, []byte("zorp"), Options{}); !errors.Is(err, broken) {
		t.Errorf("Write = %v, want %v", err, broken)
	}
}

func TestDeepAndWideText(t *testing.T) {
	for name, text := range map[string]string{
		"quotes": strings.Repeat("> ", 300) + "zorp", "lists": strings.Repeat("- ", 300) + "zorp",
		"columns": strings.Repeat("| a ", 80) + "|\n" + strings.Repeat("|---", 80) + "|\n" + strings.Repeat("| zorp ", 80) + "|",
	} {
		t.Run(name, func(t *testing.T) {
			content := document(t, text)
			if got := read(t, content); !strings.Contains(got, "zorp") {
				t.Errorf("the text is gone: %q", got)
			}
			if columns := strings.Count(parts(t, content)["word/document.xml"], "<w:gridCol "); columns > maxColumns {
				t.Errorf("the table has %d columns", columns)
			}
		})
	}
}
