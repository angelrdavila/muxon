package preview

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"html/template"
	"io"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode/utf8"

	"github.com/angelrdavila/muxon/harness/internal/docx"
)

const (
	// rawQuery asks for a file itself and not for the page that shows it.
	rawQuery = "raw"
	// printQuery asks for the page of a file without the frame around it, because only the
	// visible part of what is in a frame is printed.
	printQuery = "print"
	// maxText is the size of the largest file whose text is put on a page.
	maxText = 8 << 20
	// maxPicture is the size of the largest picture that an exported document gets.
	maxPicture = 32 << 20
)

var (
	//go:embed file.html
	fileSource   string
	fileTemplate = template.Must(template.New("file").Funcs(template.FuncMap{"size": Size}).Parse(fileSource))
)

// draw returns the page that shows a file, and the charset for its type.
func draw(name string, kind Kind, file *os.File) (page []byte, charset string, err error) {
	info, err := file.Stat()
	if err != nil {
		return nil, "", plain(err)
	}
	const isUTF8 = "; charset=utf-8"
	switch kind {
	case HTML:
		source, err := io.ReadAll(file)
		if err != nil {
			return nil, "", plain(err)
		}
		page, charset = decode(source)
		return page, charset, nil
	case Word:
		text, err := docx.Markdown(file, info.Size())
		if err != nil {
			return nil, "", err
		}
		page, err = markdownPage(name, []byte(text))
		return page, isUTF8, err
	case Markdown, Text:
		if info.Size() > maxText {
			return nil, "", fmt.Errorf("it has %s, and muxon shows text only up to %s", Size(info.Size()), Size(maxText))
		}
		source, err := io.ReadAll(file)
		if err != nil {
			return nil, "", plain(err)
		}
		if kind == Markdown {
			source, charset = decode(source)
			page, err = markdownPage(name, source)
			return page, charset, err
		}
		page, err = filePage(name, kind, info.Size(), plainText(source))
		return page, isUTF8, err
	}
	page, err = filePage(name, kind, info.Size(), "")
	return page, isUTF8, err
}

func filePage(name string, kind Kind, size int64, text string) ([]byte, error) {
	var page bytes.Buffer
	err := fileTemplate.Execute(&page, map[string]any{
		"File": path.Base(name), "Kind": string(kind), "Size": size, "Text": text,
		"Source": (&url.URL{Path: "./" + path.Base(name), RawQuery: rawQuery}).String(),
	})
	return page.Bytes(), err
}

// plainText returns a text file as UTF-8. One in an unknown encoding is read as if each byte
// was a character, which is right for the languages of Western Europe.
func plainText(source []byte) string {
	text, _ := decode(source)
	if utf8.Valid(text) {
		return strings.TrimPrefix(string(text), "\uFEFF")
	}
	characters := make([]rune, len(text))
	for i, b := range text {
		characters[i] = rune(b)
	}
	return string(characters)
}

// Size writes a number of bytes the way that people read it, such as "16.2 MB".
func Size(bytes int64) string {
	switch {
	case bytes == 1:
		return "1 byte"
	case bytes < 1000:
		return fmt.Sprintf("%d bytes", bytes)
	}
	size, unit := float64(bytes)/1000, 0
	units := []string{"kB", "MB", "GB", "TB"}
	for ; size >= 999.95 && unit < len(units)-1; unit++ {
		size /= 1000
	}
	return strings.TrimSuffix(fmt.Sprintf("%.1f", size), ".0") + " " + units[unit]
}

// MarkdownOf returns the text of a Markdown file or a Word document as Markdown.
func (s *Server) MarkdownOf(name string) (string, error) {
	name, file, err := s.start(name)
	if err != nil {
		return "", err
	}
	defer file.Close()
	kind, _, err := kindOf(name, file)
	if err != nil {
		return "", plain(err)
	}
	info, err := file.Stat()
	if err != nil {
		return "", plain(err)
	}
	switch kind {
	case Word:
		return docx.Markdown(file, info.Size())
	case Markdown, Text:
		if info.Size() > maxText {
			return "", fmt.Errorf("%s is larger than %s", name, Size(maxText))
		}
		source, err := io.ReadAll(file)
		return plainText(source), plain(err)
	}
	return "", errors.New("this file has no text that muxon can read")
}

// OpenToPrint returns an address that shows a file without the frame around it. It has the
// same limits as the one from Open, but does not load again.
func (s *Server) OpenToPrint(name string) (string, error) {
	file, err := s.File(name)
	if err != nil {
		return "", err
	}
	address, err := s.Open(file.Name)
	return address + "files/" + escaped(path.Base(file.Name)) + "?" + printQuery, err
}

// Near returns the content of a file that a document names, such as a picture in it. name is
// relative to the document, as in a link, and has to be in its folder or below.
func (s *Server) Near(document, name string) ([]byte, error) {
	if unescaped, err := url.PathUnescape(name); err == nil {
		name = unescaped
	}
	if !filepath.IsLocal(filepath.FromSlash(name)) {
		return nil, errOutside
	}
	dir := path.Dir(document)
	file, err := s.open(dir, path.Join(dir, name))
	if err != nil {
		return nil, err
	}
	defer file.Close()
	content, err := io.ReadAll(io.LimitReader(file, maxPicture+1))
	if err != nil {
		return nil, plain(err)
	}
	if len(content) > maxPicture {
		return nil, fmt.Errorf("%s is larger than %s", name, Size(maxPicture))
	}
	return content, nil
}
