package docx

import (
	"archive/zip"
	_ "embed"
	"fmt"
	"io"
	"strings"
	"time"
)

const (
	xmlHeader = `<?xml version="1.0" encoding="UTF-8" standalone="yes"?>` + "\n"
	wordSpace = ` xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"`

	relationType = "http://schemas.openxmlformats.org/officeDocument/2006/relationships/"

	documentOpen = xmlHeader + `<w:document` + wordSpace +
		` xmlns:r="http://schemas.openxmlformats.org/officeDocument/2006/relationships"` +
		` xmlns:wp="http://schemas.openxmlformats.org/drawingml/2006/wordprocessingDrawing"` +
		` xmlns:a="http://schemas.openxmlformats.org/drawingml/2006/main"` +
		` xmlns:pic="http://schemas.openxmlformats.org/drawingml/2006/picture"` +
		` xmlns:mc="http://schemas.openxmlformats.org/markup-compatibility/2006"` +
		` xmlns:w14="http://schemas.microsoft.com/office/word/2010/wordml" mc:Ignorable="w14"><w:body>`
	documentClose = `<w:sectPr><w:pgSz w:w="12240" w:h="15840"/><w:pgMar w:top="1440" w:right="1440" w:bottom="1440" w:left="1440" w:header="720" w:footer="720" w:gutter="0"/></w:sectPr></w:body></w:document>`

	contentTypes = xmlHeader + `<Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types">` +
		`<Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/>` +
		`<Default Extension="xml" ContentType="application/xml"/>` +
		`<Default Extension="png" ContentType="image/png"/><Default Extension="jpeg" ContentType="image/jpeg"/><Default Extension="gif" ContentType="image/gif"/>` +
		`<Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/>` +
		`<Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/>` +
		`<Override PartName="/word/numbering.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.numbering+xml"/>` +
		`<Override PartName="/word/settings.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.settings+xml"/>` +
		`<Override PartName="/word/fontTable.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.fontTable+xml"/>` +
		`<Override PartName="/docProps/core.xml" ContentType="application/vnd.openxmlformats-package.core-properties+xml"/></Types>`

	packageRelations = xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">` +
		`<Relationship Id="rId1" Type="` + relationType + `officeDocument" Target="word/document.xml"/>` +
		`<Relationship Id="rId2" Type="http://schemas.openxmlformats.org/package/2006/relationships/metadata/core-properties" Target="docProps/core.xml"/></Relationships>`

	// settings has the mode of a current version, or else Word opens a document as an old one.
	settings = xmlHeader + `<w:settings` + wordSpace + `><w:defaultTabStop w:val="720"/><w:compat><w:compatSetting w:name="compatibilityMode" w:uri="http://schemas.microsoft.com/office/word" w:val="15"/></w:compat></w:settings>`

	fontTable = xmlHeader + `<w:fonts` + wordSpace + `>` +
		`<w:font w:name="Arial"><w:panose1 w:val="020B0604020202020204"/><w:charset w:val="00"/><w:family w:val="swiss"/><w:pitch w:val="variable"/></w:font>` +
		`<w:font w:name="Courier New"><w:panose1 w:val="02070309020205020404"/><w:charset w:val="00"/><w:family w:val="modern"/><w:pitch w:val="fixed"/></w:font></w:fonts>`
)

var (
	//go:embed styles.xml
	styles string

	// written is the time of every file in a document, because the time of day would make the
	// same text give another document. It is the first one that a zip file can hold.
	written = time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)

	// ownParts are the parts that the document always leads to.
	ownParts = []string{"styles", "numbering", "settings", "fontTable"}
)

// relation leads from the document to another file or to an address.
type relation struct {
	kind, target string
	external     bool
}

// relate returns the name of a new relation.
func (d *writer) relate(kind, target string, external bool) string {
	d.relations = append(d.relations, relation{kind, target, external})
	return fmt.Sprintf("rId%d", len(ownParts)+len(d.relations))
}

// save writes the document as a zip file.
func (d *writer) save(w io.Writer, title string) error {
	if d.body.Len() == 0 {
		d.body.WriteString("<w:p/>")
	}
	files := zip.NewWriter(w)
	for _, file := range [][2]string{
		{"[Content_Types].xml", contentTypes},
		{"_rels/.rels", packageRelations},
		{"docProps/core.xml", properNames(title)},
		{"word/document.xml", documentOpen + d.body.String() + documentClose},
		{"word/_rels/document.xml.rels", d.documentRelations()},
		{"word/styles.xml", styles},
		{"word/numbering.xml", xmlHeader + `<w:numbering` + wordSpace + `>` + d.abstractLists.String() + d.lists.String() + `</w:numbering>`},
		{"word/settings.xml", settings},
		{"word/fontTable.xml", fontTable},
	} {
		if err := add(files, file[0], []byte(file[1])); err != nil {
			return err
		}
	}
	for _, picture := range d.media {
		if err := add(files, "word/media/"+picture.file, picture.content); err != nil {
			return err
		}
	}
	return files.Close()
}

func add(files *zip.Writer, name string, content []byte) error {
	file, err := files.CreateHeader(&zip.FileHeader{Name: name, Method: zip.Deflate, Modified: written})
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	return err
}

func properNames(title string) string {
	if title != "" {
		title = "<dc:title>" + escape(title) + "</dc:title>"
	}
	return xmlHeader + `<cp:coreProperties xmlns:cp="http://schemas.openxmlformats.org/package/2006/metadata/core-properties" xmlns:dc="http://purl.org/dc/elements/1.1/">` + title + `</cp:coreProperties>`
}

func (d *writer) documentRelations() string {
	var out strings.Builder
	out.WriteString(xmlHeader + `<Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships">`)
	for i, part := range ownParts {
		fmt.Fprintf(&out, `<Relationship Id="rId%d" Type="%s%s" Target="%s.xml"/>`, i+1, relationType, part, part)
	}
	for i, r := range d.relations {
		mode := ""
		if r.external {
			mode = ` TargetMode="External"`
		}
		fmt.Fprintf(&out, `<Relationship Id="rId%d" Type="%s%s" Target="%s"%s/>`, len(ownParts)+i+1, relationType, r.kind, escape(r.target), mode)
	}
	out.WriteString("</Relationships>")
	return out.String()
}
