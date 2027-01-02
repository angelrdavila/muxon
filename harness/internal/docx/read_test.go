package docx

import (
	"archive/zip"
	"bytes"
	"io"
	"strings"
	"testing"
	"unicode"

	"github.com/yuin/goldmark/ast"
	"github.com/yuin/goldmark/text"
)

const relationsOpen = `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`

// zipped returns a zip file with files.
func zipped(t testing.TB, files map[string]string) []byte {
	t.Helper()
	var out bytes.Buffer
	archive := zip.NewWriter(&out)
	for name, content := range files {
		file, err := archive.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := io.WriteString(file, content); err != nil {
			t.Fatal(err)
		}
	}
	if err := archive.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// made returns a document with a body and other parts. A part leads from the document by its
// name.
func made(t testing.TB, body string, others map[string]string) []byte {
	t.Helper()
	const spaces = ` xmlns:r="r" xmlns:mc="mc" xmlns:wp="wp" xmlns:a="a" xmlns:v="v" xmlns:o="o" xmlns:m="m" xmlns:wps="wps"`
	files := map[string]string{
		"_rels/.rels":               relationsOpen + `<Relationship Id="a" Type="` + relationType + `officeDocument" Target="/texte/zorp.xml"/></Relationships>`,
		"texte/zorp.xml":            `<w:document` + wordSpace + spaces + `><w:body>` + body + `</w:body></w:document>`,
		"texte/_rels/zorp.xml.rels": relationsOpen,
	}
	links := relationsOpen + others["links"]
	for kind, content := range others {
		if kind == "links" {
			continue
		}
		links += `<Relationship Id="part-` + kind + `" Type="` + relationType + kind + `" Target="` + kind + `.xml"/>`
		files["texte/"+kind+".xml"] = `<w:part` + wordSpace + spaces + `>` + content + `</w:part>`
	}
	files["texte/_rels/zorp.xml.rels"] = links + "</Relationships>"
	return zipped(t, files)
}

func inStyle(style, text string) string {
	return `<w:p><w:pPr><w:pStyle w:val="` + style + `"/></w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
}

func plainParagraph(text string) string { return `<w:p><w:r><w:t>` + text + `</w:t></w:r></w:p>` }

func numbered(list, level, text string) string {
	return `<w:p><w:pPr><w:numPr><w:ilvl w:val="` + level + `"/><w:numId w:val="` + list + `"/></w:numPr></w:pPr><w:r><w:t>` + text + `</w:t></w:r></w:p>`
}

const zorpLists = `<w:abstractNum w:abstractNumId="1">
	<w:lvl w:ilvl="0"><w:start w:val="1"/><w:numFmt w:val="decimal"/><w:lvlText w:val="%1."/><w:pPr><w:ind w:left="720"/></w:pPr></w:lvl>
	<w:lvl w:ilvl="1"><w:start w:val="1"/><w:numFmt w:val="lowerLetter"/><w:lvlText w:val="%1.%2"/><w:pPr><w:ind w:start="1in"/></w:pPr></w:lvl>
</w:abstractNum>
<w:abstractNum w:abstractNumId="2"><w:lvl w:ilvl="0"><w:numFmt w:val="bullet"/><w:lvlText w:val="-"/></w:lvl><w:lvl w:ilvl="1"><w:numFmt w:val="bullet"/><w:lvlText w:val="☐"/></w:lvl></w:abstractNum>
<w:num w:numId="1"><w:abstractNumId w:val="1"/></w:num>
<w:num w:numId="2"><w:abstractNumId w:val="2"/></w:num>
<w:num w:numId="3"><w:abstractNumId w:val="1"/><w:lvlOverride w:ilvl="0"><w:startOverride w:val="5"/></w:lvlOverride></w:num>`

func TestReadsOtherPrograms(t *testing.T) {
	fixed := `<w:font w:name="Zorp Mono"><w:pitch w:val="fixed"/></w:font>`
	run := func(properties, text string) string {
		return `<w:r><w:rPr>` + properties + `</w:rPr><w:t xml:space="preserve">` + text + `</w:t></w:r>`
	}
	for _, test := range []struct {
		name, body string
		others     map[string]string
		want       string
	}{
		{
			"styles of another language",
			inStyle("Titel", "Bericht") + inStyle("berschrift1", "Zorp") + inStyle("Eigene", "Quux") + inStyle("Verzeichnis", "Inhalt") + inStyle("Absatz", "Text"),
			map[string]string{"styles": `<w:style w:type="paragraph" w:default="1" w:styleId="Standard"><w:name w:val="Normal"/></w:style>
				<w:style w:type="paragraph" w:styleId="Titel"><w:name w:val="Title"/></w:style>
				<w:style w:type="paragraph" w:styleId="berschrift1"><w:name w:val="heading 1"/></w:style>
				<w:style w:type="paragraph" w:styleId="berschrift3"><w:name w:val="Kapitel"/><w:pPr><w:outlineLvl w:val="2"/></w:pPr></w:style>
				<w:style w:type="paragraph" w:styleId="Eigene"><w:name w:val="Meins"/><w:basedOn w:val="berschrift3"/></w:style>
				<w:style w:type="paragraph" w:styleId="Verzeichnis"><w:name w:val="TOC Heading"/><w:basedOn w:val="berschrift1"/><w:pPr><w:outlineLvl w:val="9"/></w:pPr></w:style>
				<w:style w:type="paragraph" w:styleId="Absatz"><w:name w:val="Absatz"/><w:basedOn w:val="Absatz"/></w:style>`},
			"# Bericht\n\n# Zorp\n\n### Quux\n\nInhalt\n\nText\n",
		},
		{"level of the paragraph itself", `<w:p><w:pPr><w:outlineLvl w:val="1"/></w:pPr><w:r><w:t>Zorp</w:t></w:r></w:p>`, nil, "## Zorp\n"},
		{"numbered headings", inStyle("H", "Zorp") + inStyle("H", "Quux"), map[string]string{
			"numbering": zorpLists, "styles": `<w:style w:type="paragraph" w:styleId="H"><w:name w:val="Heading 2"/><w:pPr><w:numPr><w:ilvl w:val="1"/><w:numId w:val="1"/></w:numPr></w:pPr></w:style>`,
		}, "## 1.a Zorp\n\n## 1.b Quux\n"},
		{
			"looks of styles", `<w:p>` + run(`<w:rStyle w:val="fett"/>`, "bold") + run(``, " not ") + run(`<w:rStyle w:val="fett"/><w:b w:val="0"/><w:i w:val="1"/>`, "italic") + run(`<w:dstrike/>`, " gone") + run(`<w:vanish/>`, "hidden") + `</w:p>`,
			map[string]string{"styles": `<w:style w:type="character" w:styleId="fett"><w:name w:val="Strong"/><w:rPr><w:b/></w:rPr></w:style>`},
			"**bold** not _italic_ ~~gone~~\n",
		},
		{
			"code", `<w:p>` + run(`<w:rFonts w:ascii="Zorp Mono"/>`, "a := 1") + `</w:p><w:p>` + run(`<w:rFonts w:ascii="Zorp Mono"/>`, "  b*c") + `</w:p><w:p>` + run(``, "use ") + run(`<w:rFonts w:ascii="Zorp Mono"/>`, "d*e") + `</w:p>`,
			map[string]string{"fontTable": fixed},
			"```\na := 1\n  b*c\n```\n\nuse `d*e`\n",
		},
		{
			"code of a style", inStyle("Mono", "a") + inStyle("Mono", "") + inStyle("Mono", "b") + plainParagraph("c"),
			map[string]string{"fontTable": fixed, "styles": `<w:style w:type="paragraph" w:styleId="Mono"><w:rPr><w:rFonts w:ascii="Zorp Mono"/></w:rPr></w:style>`},
			"```\na\n\nb\n```\n\nc\n",
		},
		{
			"all in a font of fixed width", `<w:p>` + run(`<w:rFonts w:ascii="Zorp Mono"/>`, "a letter") + `</w:p>`,
			map[string]string{"fontTable": fixed, "styles": `<w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Zorp Mono"/></w:rPr></w:rPrDefault></w:docDefaults>`},
			"a letter\n",
		},
		{
			"numbers go on and start again", numbered("1", "0", "one") + numbered("1", "1", "a") + plainParagraph("between") + numbered("1", "0", "two") + numbered("3", "0", "five") + numbered("3", "1", "a"),
			map[string]string{"numbering": zorpLists},
			"1. one\n   1. a\n\nbetween\n\n2. two\n\n5) five\n   1. a\n",
		},
		{
			"bullets", numbered("2", "0", "zorp") + numbered("2", "1", "a task") + numbered("2", "0", "☒ done") + numbered("0", "0", "not listed") + numbered("99", "0", "unknown list"),
			map[string]string{"numbering": zorpLists},
			"- zorp\n  - [ ] a task\n- [x] done\n\nnot listed\n\nunknown list\n",
		},
		{
			"links", `<w:p><w:hyperlink r:id="web" w:anchor="part"><w:r><w:t>web</w:t></w:r></w:hyperlink><w:r><w:t xml:space="preserve"> </w:t></w:r><w:hyperlink r:id="file"><w:r><w:t>file</w:t></w:r></w:hyperlink><w:r><w:t xml:space="preserve"> </w:t></w:r><w:hyperlink w:anchor="here"><w:r><w:t>here</w:t></w:r></w:hyperlink></w:p>`,
			map[string]string{"links": `<Relationship Id="web" Type="x/hyperlink" Target="https://zorp.example/a b" TargetMode="External"/><Relationship Id="file" Type="x/hyperlink" Target="file:///c:/zorp" TargetMode="External"/>`},
			"[web](https://zorp.example/a%20b#part) file here\n",
		},
		{
			"fields", `<w:p><w:r><w:fldChar w:fldCharType="begin"/></w:r><w:r><w:instrText> HYPERLINK "https://zorp</w:instrText></w:r><w:r><w:instrText>.example" \l "a" \o "tip" </w:instrText></w:r><w:r><w:fldChar w:fldCharType="separate"/></w:r><w:r><w:t>link</w:t></w:r><w:r><w:fldChar w:fldCharType="end"/></w:r><w:r><w:t xml:space="preserve"> page </w:t></w:r><w:fldSimple w:instr="PAGE"><w:r><w:t>7</w:t></w:r></w:fldSimple><w:fldSimple w:instr="hyperlink &quot;https://quux.example&quot;"><w:r><w:t xml:space="preserve"> quux</w:t></w:r></w:fldSimple></w:p>`,
			nil, "[link](https://zorp.example#a) page 7 [quux](https://quux.example)\n",
		},
		{"revisions", `<w:p><w:r><w:t xml:space="preserve">a </w:t></w:r><w:ins><w:r><w:t>new</w:t></w:r></w:ins><w:del><w:r><w:delText>old</w:delText><w:t>old</w:t></w:r></w:del><w:moveFrom><w:r><w:t>moved</w:t></w:r></w:moveFrom><w:moveTo><w:r><w:t xml:space="preserve"> here</w:t></w:r></w:moveTo></w:p>`, nil, "a new here\n"},
		{"controls and what is not known", `<w:sdt><w:sdtPr><w:zorp><w:t>no</w:t></w:zorp></w:sdtPr><w:sdtContent>` + plainParagraph("in a control") + `</w:sdtContent></w:sdt><w:zorp><w:quux>` + plainParagraph("in zorp") + `</w:quux><w:r><w:t>loose</w:t></w:r></w:zorp><w:p><w:flib><w:r><w:grault><w:t>deep</w:t></w:grault></w:r></w:flib></w:p>`, nil, "in a control\n\nin zorp\n\nloose\n\ndeep\n"},
		{"text box", `<w:p><w:r><w:t>before</w:t></w:r><w:r><mc:AlternateContent><mc:Choice Requires="wps"><w:drawing><wp:docPr id="1" descr="a box"/><wps:txbx><w:txbxContent>` + plainParagraph("boxed") + `</w:txbxContent></wps:txbx></w:drawing></mc:Choice><mc:Fallback><w:pict><v:textbox><w:txbxContent>` + plainParagraph("boxed again") + `</w:txbxContent></v:textbox></w:pict></mc:Fallback></mc:AlternateContent></w:r><w:r><w:t xml:space="preserve"> and after</w:t></w:r></w:p>`, nil, "before and after\n\nboxed\n"},
		{"pictures", `<w:p><w:r><w:drawing><wp:docPr id="1" name="Picture 1" descr="A *zorp*"/><a:blip/></w:drawing></w:r></w:p><w:p><w:r><w:pict><v:shape alt="old"><v:imagedata/></v:shape></w:pict></w:r></w:p><w:p><w:r><w:drawing><wp:docPr id="2"/><wps:line/></w:drawing></w:r></w:p>`, nil, "_\\[picture: A \\*zorp\\*\\]_\n\n_\\[picture: old\\]_\n"},
		{"lines", `<w:p><w:r><w:pict><v:rect o:hr="t"/></w:pict></w:r></w:p>` + plainParagraph("zorp") + `<w:p><w:pPr><w:pBdr><w:bottom w:val="single"/></w:pBdr></w:pPr></w:p>`, nil, "---\n\nzorp\n\n---\n"},
		{
			"notes", `<w:p><w:r><w:t>zorp</w:t></w:r><w:r><w:footnoteReference w:id="2"/></w:r><w:r><w:t>, quux</w:t></w:r><w:r><w:endnoteReference w:id="2"/></w:r></w:p>`,
			map[string]string{"footnotes": `<w:footnote w:id="0"><w:p><w:r><w:t>separator</w:t></w:r></w:p></w:footnote><w:footnote w:id="2"><w:p><w:r><w:footnoteRef/></w:r><w:r><w:t xml:space="preserve"> the foot</w:t></w:r></w:p></w:footnote>`, "endnotes": `<w:endnote w:id="2">` + plainParagraph("the end") + `</w:endnote>`},
			"zorp\\[1\\], quux\\[2\\]\n\n---\n\n\\[1\\] the foot\n\n\\[2\\] the end\n",
		},
		{"characters", `<w:p><w:r><w:t>a</w:t><w:tab/><w:t>b</w:t><w:noBreakHyphen/><w:t>c</w:t><w:sym w:font="Zorp" w:char="2713"/><w:sym w:font="Wingdings" w:char="F0FC"/><w:br/><w:t># d</w:t><w:cr/><w:t>1. e</w:t></w:r></w:p>`, nil, "a\tb\u2011c✓\uFFFD\\\n\\# d\\\n1\\. e\n"},
		{"formula", `<w:p><m:oMath><m:f><m:num><m:r><m:t>a</m:t></m:r></m:num><m:den><m:r><m:t>b</m:t></m:r></m:den></m:f><m:r><m:t>=x</m:t></m:r><m:sup><m:r><m:t>2</m:t></m:r></m:sup></m:oMath></w:p>`, nil, "a/b=x^2\n"},
		{
			"quote styles", inStyle("Zitat", "zorp") + `<w:p><w:pPr><w:pBdr><w:left w:val="thick"/></w:pBdr></w:pPr><w:r><w:t>bar</w:t></w:r></w:p><w:p><w:pPr><w:pBdr><w:top w:val="single"/><w:left w:val="single"/><w:right w:val="single"/></w:pBdr></w:pPr><w:r><w:t>framed</w:t></w:r></w:p>`,
			map[string]string{"styles": `<w:style w:type="paragraph" w:styleId="Zitat"><w:name w:val="Intense Quote"/></w:style>`},
			"> zorp\n>\n> bar\n\nframed\n",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := read(t, made(t, test.body, test.others)); got != test.want {
				t.Errorf("the document is read as\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestReadsTables(t *testing.T) {
	cell := func(properties, content string) string {
		return `<w:tc><w:tcPr>` + properties + `</w:tcPr>` + content + `</w:tc>`
	}
	row := func(cells ...string) string { return `<w:tr>` + strings.Join(cells, "") + `</w:tr>` }
	table := func(rows ...string) string {
		return `<w:tbl><w:tblPr><w:tblStyle w:val="zorp"/></w:tblPr><w:tblGrid><w:gridCol/></w:tblGrid>` + strings.Join(rows, "") + `</w:tbl>`
	}
	bold := `<w:p><w:r><w:rPr><w:b/></w:rPr><w:t>Zorp</w:t></w:r></w:p>`
	right := `<w:p><w:pPr><w:jc w:val="end"/></w:pPr><w:r><w:t>5</w:t></w:r></w:p>`
	for _, test := range []struct{ name, body, want string }{
		{
			"merged cells", table(row(cell(`<w:gridSpan w:val="2"/>`, bold), cell(`<w:vMerge w:val="restart"/>`, plainParagraph("down"))), row(cell(``, plainParagraph("a|b")), cell(``, plainParagraph("c")), cell(`<w:vMerge/>`, plainParagraph("covered")))),
			"| Zorp |  | down |\n| --- | --- | --- |\n| a\\|b | c |  |\n",
		},
		{
			"rows of different lengths", table(row(cell(``, plainParagraph("a"))), row(cell(``, plainParagraph("b")), cell(``, right))),
			"| a |  |\n| --- | --: |\n| b | 5 |\n",
		},
		{
			"blocks in cells", table(row(cell(``, plainParagraph("a")), cell(``, plainParagraph("b"))), row(cell(``, plainParagraph("c")+plainParagraph("d")+numbered("2", "0", "e")), cell(``, table(row(cell(``, plainParagraph("f")), cell(``, plainParagraph("g"))), row(cell(``, plainParagraph("h"))))))),
			"| a | b |\n| --- | --- |\n| c<br>d<br>• e | f \\| g<br>h |\n",
		},
		{
			"a deleted row", table(row(cell(``, plainParagraph("a")), cell(``, right)), `<w:tr><w:trPr><w:del/></w:trPr>`+cell(``, plainParagraph("old"))+`</w:tr>`),
			"| a | 5 |\n| --- | --: |\n",
		},
		{
			"rows in a control", `<w:tbl><w:sdt><w:sdtContent>` + row(cell(``, plainParagraph("a")), `<w:sdt><w:sdtContent>`+cell(``, plainParagraph("b"))+`</w:sdtContent></w:sdt>`) + `</w:sdtContent></w:sdt></w:tbl>`,
			"| a | b |\n| --- | --- |\n",
		},
		{"one cell is a box", table(row(cell(``, inStyle("none", "zorp")+numbered("2", "0", "quux")))), "zorp\n\n- quux\n"},
		{"no rows", table() + plainParagraph("zorp"), "zorp\n"},
	} {
		t.Run(test.name, func(t *testing.T) {
			if got := read(t, made(t, test.body, map[string]string{"numbering": zorpLists})); got != test.want {
				t.Errorf("the table is read as\n%s\nwant\n%s", got, test.want)
			}
		})
	}
}

func TestOldFormsOfADocument(t *testing.T) {
	body := `<w:document` + wordSpace + `><w:body>` + plainParagraph("zorp") + `</w:body></w:document>`
	for name, files := range map[string]map[string]string{
		"without relations":    {"word/document.xml": body},
		"names in other forms": {`_RELS\.rels`: relationsOpen + `<Relationship Id="a" Type="x/officeDocument" Target="Word/Main.xml"/></Relationships>`, `word\main.xml`: body},
	} {
		if got := read(t, zipped(t, files)); got != "zorp\n" {
			t.Errorf("%s: read as %q", name, got)
		}
	}
}

func TestRefusesWhatIsNoDocument(t *testing.T) {
	good := made(t, plainParagraph("zorp"), nil)
	bomb := strings.Repeat(plainParagraph("zorp"), 1000)
	for _, test := range []struct {
		name    string
		content []byte
		want    string
	}{
		{"empty", nil, "this is not a Word document"},
		{"garbage", []byte("zorp quux"), "this is not a Word document"},
		{"another zip file", zipped(t, map[string]string{"zorp.txt": "quux"}), "this is not a Word document"},
		{"a spreadsheet", zipped(t, map[string]string{"_rels/.rels": relationsOpen + `<Relationship Id="a" Type="x/officeDocument" Target="xl/workbook.xml"/></Relationships>`, "xl/workbook.xml": "<workbook/>"}), "this is not a Word document"},
		{"an old document", []byte(oldFormat + "zorp"), "old version of Word"},
		{"a part of the file", good[:len(good)/2], "this is not a Word document"},
		{"no end", zipped(t, map[string]string{"word/document.xml": `<w:document` + wordSpace + `><w:body><w:p>`}), "the Word document is damaged"},
		{"no XML", zipped(t, map[string]string{"word/document.xml": "zorp < quux"}), "the Word document is damaged"},
		{"far too large", made(t, strings.Repeat(bomb, maxContent/len(bomb)+1), nil), "the Word document is too large"},
		{"large in all parts together", made(t, strings.Repeat(bomb, maxContent/len(bomb)/2+1), map[string]string{"styles": strings.Repeat(" ", maxContent/2)}), "the Word document is too large"},
		{"nested deeply", made(t, strings.Repeat("<w:zorp>", 100_000)+strings.Repeat("</w:zorp>", 100_000), nil), "nested too deeply"},
	} {
		t.Run(test.name, func(t *testing.T) {
			text, err := Markdown(bytes.NewReader(test.content), int64(len(test.content)))
			if err == nil || !strings.Contains(err.Error(), test.want) {
				t.Errorf("read as %.80q, %v, want the error %q", text, err, test.want)
			}
		})
	}
}

func FuzzMarkdown(f *testing.F) {
	f.Add([]byte("zorp"))
	f.Add(made(f, plainParagraph("zorp"), map[string]string{"numbering": zorpLists}))
	f.Add([]byte(numbered("1", "0", "one") + numbered("1", "8", "a") + numbered("2", "1", "☐ b") + numbered("3", "0", "`c`")))
	f.Add([]byte(`<w:p><w:r><w:fldChar w:fldCharType="begin"/><w:instrText>HYPERLINK "https://a" \l</w:instrText><w:fldChar w:fldCharType="separate"/><w:t>x</w:t><w:drawing><w:txbxContent><w:tbl><w:tr><w:tc><w:p/></w:tc></w:tr></w:tbl></w:txbxContent></w:drawing></w:r></w:p>`))
	f.Add([]byte(`<w:tbl><w:tr><w:trPr><w:gridBefore w:val="3"/></w:trPr><w:tc><w:tcPr><w:gridSpan w:val="99999999999"/></w:tcPr><w:p><w:pPr><w:pBdr><w:left w:val="triple"/></w:pBdr><w:ind w:left="-5.5cm"/></w:pPr><m:den><w:t>x</w:t></m:den></w:p></w:tc></w:tr><w:tr/></w:tbl>`))
	f.Fuzz(func(t *testing.T, content []byte) {
		if !bytes.HasPrefix(content, []byte("PK")) {
			content = made(t, string(content), map[string]string{"numbering": zorpLists, "styles": string(content)})
		}
		first, err := Markdown(bytes.NewReader(content), int64(len(content)))
		if again, other := Markdown(bytes.NewReader(content), int64(len(content))); again != first || (err == nil) != (other == nil) {
			t.Errorf("the document is read as %q, %v and as %q, %v", first, err, again, other)
		}
	})
}

// FuzzWrite checks that every text makes a document that can be read.
func FuzzWrite(f *testing.F) {
	f.Add(everything)
	f.Add("1. - > [ ] a\n\t\n<div>\n<br><img src=x alt='y'>\n</div>\n![a](b \"c\")\x00")
	f.Fuzz(func(t *testing.T, markdown string) {
		content := document(t, markdown)
		for name, part := range parts(t, content) {
			if !strings.HasPrefix(name, "word/media/") {
				checkXML(t, name, part)
			}
		}
		read(t, content)
	})
}

// shown returns the text that a reader of Markdown sees, without space.
func shown(t *testing.T, markdown string) string {
	t.Helper()
	source := []byte(markdown)
	root := gfm.Parser().Parse(text.NewReader(source))
	if root.ChildCount() > 1 || root.FirstChild() != nil && root.FirstChild().Kind() != ast.KindParagraph {
		t.Errorf("%q is not one paragraph", markdown)
	}
	var out strings.Builder
	err := ast.Walk(root, func(n ast.Node, entering bool) (ast.WalkStatus, error) {
		if !entering {
			return ast.WalkContinue, nil
		}
		switch n := n.(type) {
		case *ast.AutoLink:
			out.Write(n.Label(source))
		case *ast.CodeSpan:
			d := writer{source: source}
			out.WriteString(d.plain(n))
			return ast.WalkSkipChildren, nil
		case *ast.Text:
			out.WriteString(decode(n.Segment.Value(source)))
		case *ast.RawHTML, *ast.Image:
			t.Errorf("%q has a %s", markdown, n.Kind())
		}
		return ast.WalkContinue, nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return withoutSpace(out.String())
}

func withoutSpace(text string) string {
	return strings.Map(func(r rune) rune {
		if unicode.IsSpace(r) {
			return -1
		}
		return r
	}, text)
}

// FuzzLooks checks that a text shows as it is, whatever the looks of its parts.
func FuzzLooks(f *testing.F) {
	for _, words := range []string{"zorp|. |quux", "a*b|_c_|(d)", "`|x|`", "1. zorp|\n- |a", "![|x|](y)", "a |b| c", "\\|*|\\", "http://a.b/_|c|_", "&amp;|&|#35;", "€|€|a", "~~|a|~~", "~|0", "]:", "0|@0.0", "0|0@0.0 0", "https://a|b|.example, c", "\\\n0", "||~", "0|00|0", "\ta|\n|:--"} {
		for _, looks := range []string{"\x01\x00\x02", "\x01\x03\x02", "\x08\x01\x09", "\x10\x11\x02", "\x04\x05\x07", "\x02\x01\x00", "\x18\x10\x01", "\x03\x01", "\x18"} {
			f.Add(words, looks)
		}
	}
	f.Fuzz(func(t *testing.T, words, looks string) {
		var l line
		if looks == "" {
			return
		}
		for i, word := range strings.Split(strings.Map(allowed, strings.ToValidUTF8(words, "")), "|") {
			bits := looks[i%len(looks)]
			own := look{bold: bits&1 != 0, italic: bits&2 != 0, strike: bits&4 != 0, code: bits&8 != 0}
			if bits&16 != 0 {
				own.link = "https://zorp.example/(a)&amp;b"
			}
			if word = strings.Map(spacedButBreaks, word); word != "" {
				l.add(word, own)
			}
		}
		l.trim()
		want := withoutSpace(l.text.String()[l.from:l.to])
		markdown := l.markdown(inText)
		if got := shown(t, markdown); got != want {
			t.Errorf("%q with %q becomes %q, which shows %q", words, looks, markdown, got)
		}
	})
}

func spacedButBreaks(r rune) rune {
	if r == '\r' {
		return ' '
	}
	return r
}
