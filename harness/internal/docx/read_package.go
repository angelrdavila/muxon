package docx

import (
	"archive/zip"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"path"
	"strings"
)

const (
	// maxContent is how much of a document is read, because a small file can hold far more
	// than fits in memory.
	maxContent = 64 << 20
	// maxNesting is how deeply the elements of a document may be nested.
	maxNesting = 256
	// oldFormat is the start of a file that an old version of Word wrote, and also of a
	// document with a password.
	oldFormat = "\xD0\xCF\x11\xE0\xA1\xB1\x1A\xE1"

	usualDocument = "word/document.xml"
)

var (
	errNotWord  = errors.New("this is not a Word document")
	errOldWord  = errors.New("this is a document of an old version of Word, or it has a password: save it as .docx without a password")
	errTooLarge = fmt.Errorf("the Word document is too large: it has more than %d MB of text", maxContent>>20)
	errNesting  = errors.New("the Word document is too complex: its content is nested too deeply")
	errMissing  = errors.New("the file has no such part")
)

// archive is the zip file of a document that is being read.
type archive struct {
	files map[string]*zip.File
	// left is how much may still be read.
	left int64
}

func openArchive(r io.ReaderAt, size int64) (*archive, error) {
	start := make([]byte, len(oldFormat))
	if n, _ := r.ReadAt(start, 0); string(start[:n]) == oldFormat { // zip.NewReader reports what can't be read
		return nil, errOldWord
	}
	files, err := zip.NewReader(r, size)
	if errors.Is(err, zip.ErrFormat) {
		return nil, errNotWord
	}
	if err != nil {
		return nil, damaged(err)
	}
	a := &archive{files: map[string]*zip.File{}, left: maxContent}
	for _, file := range files.File {
		if name := partName(file.Name); a.files[name] == nil {
			a.files[name] = file
		}
	}
	return a, nil
}

func damaged(err error) error {
	for _, plain := range []error{errNotWord, errTooLarge, errNesting} {
		if errors.Is(err, plain) {
			return plain
		}
	}
	return fmt.Errorf("the Word document is damaged: %w", err)
}

// partName returns the name of a part in one form. Upper and lower case are the same.
func partName(name string) string {
	return strings.ToLower(strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, `\`, "/")), "/"))
}

// limited counts what is read of a part, and stops when the document has too much.
type limited struct {
	io.Reader
	left *int64
}

func (l limited) Read(p []byte) (int, error) {
	n, err := l.Reader.Read(p)
	if *l.left -= int64(n); *l.left < 0 {
		return 0, errTooLarge
	}
	return n, err
}

// read calls visit for the elements in the root of a part, and returns the name of the root.
// The error is errMissing if there is no such part.
func (a *archive) read(name string, visit visitor) (root string, err error) {
	file := a.files[partName(name)]
	if file == nil {
		return "", errMissing
	}
	content, err := file.Open()
	if err != nil {
		return "", err
	}
	defer content.Close()
	e := &elements{decoder: xml.NewDecoder(limited{content, &a.left})}
	err = e.inside(func(start xml.StartElement) error {
		root = start.Name.Local
		return e.inside(func(start xml.StartElement) error { return visit(e, start) })
	})
	return root, err
}

// link is where a relation of a part leads.
type link struct {
	kind, target string
	external     bool
}

// relations returns what a part leads to, by the names that it has for them.
func (a *archive) relations(part string) (map[string]link, error) {
	links := map[string]link{}
	folder, file := path.Split(part)
	_, err := a.read(folder+"_rels/"+file+".rels", func(_ *elements, start xml.StartElement) error {
		found := link{kind: path.Base(attribute(start, "Type")), target: attribute(start, "Target"), external: attribute(start, "TargetMode") == "External"}
		if !found.external && !strings.HasPrefix(found.target, "/") {
			found.target = folder + found.target
		}
		links[attribute(start, "Id")] = found
		return nil
	})
	if errors.Is(err, errMissing) {
		return links, nil
	}
	return links, err
}

// document returns the name of the part with the text.
func (a *archive) document() (string, error) {
	links, err := a.relations("")
	if err != nil {
		return "", err
	}
	for _, found := range links {
		if found.kind == "officeDocument" && a.files[partName(found.target)] != nil {
			return found.target, nil
		}
	}
	if a.files[usualDocument] == nil {
		return "", errNotWord
	}
	return usualDocument, nil
}

type visitor func(e *elements, start xml.StartElement) error

// elements goes through the elements of a part. It keeps nothing of them, so that the size
// of a document hardly counts.
type elements struct {
	decoder *xml.Decoder
	depth   int
}

// inside calls visit for each element in the one that is being read, until the end of that.
// Visit can go inside the element that it gets. What it does not read is skipped.
func (e *elements) inside(visit func(start xml.StartElement) error) error {
	for {
		token, err := e.decoder.Token()
		if err == io.EOF && e.depth == 0 {
			return nil
		}
		if err != nil {
			return err
		}
		switch token := token.(type) {
		case xml.StartElement:
			if err := e.enter(token, visit); err != nil {
				return err
			}
		case xml.EndElement:
			e.depth--
			return nil
		}
	}
}

func (e *elements) enter(start xml.StartElement, visit func(start xml.StartElement) error) error {
	e.depth++
	if e.depth > maxNesting {
		return errNesting
	}
	depth := e.depth
	if err := visit(start); err != nil {
		return err
	}
	if e.depth < depth {
		return nil
	}
	e.depth--
	return e.decoder.Skip()
}

// text returns the text directly in the element that is being read.
func (e *elements) text() (string, error) {
	var out strings.Builder
	for {
		token, err := e.decoder.Token()
		if err != nil {
			return "", err
		}
		switch token := token.(type) {
		case xml.CharData:
			out.Write(token)
		case xml.StartElement:
			if err := e.decoder.Skip(); err != nil {
				return "", err
			}
		case xml.EndElement:
			e.depth--
			return out.String(), nil
		}
	}
}

// attribute returns the value of an attribute. The namespace does not count, because there
// are two for everything in a document.
func attribute(start xml.StartElement, name string) string {
	value, _ := lookup(start, name)
	return value
}

func lookup(start xml.StartElement, name string) (string, bool) {
	for _, a := range start.Attr {
		if a.Name.Local == name {
			return a.Value, true
		}
	}
	return "", false
}
