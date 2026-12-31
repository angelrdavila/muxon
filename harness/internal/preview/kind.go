package preview

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path"
	"strings"
	"time"
)

// Kind is how a file can be shown. A file of any kind has a page, which at least says what
// the file is.
type Kind string

const (
	HTML     Kind = "html"
	Markdown Kind = "markdown"
	// Word is a document of a word processor, whose text is shown.
	Word Kind = "word"
	// PDF has no page in a browser, because the frame around a page keeps the viewer of the
	// browser out.
	PDF     Kind = "pdf"
	Picture Kind = "picture"
	// Media is sound or video.
	Media Kind = "media"
	Text  Kind = "text"
	// Other is a file that only its own program can show.
	Other Kind = "other"
)

// HasPage reports whether the page of such a file shows its content.
func (k Kind) HasPage() bool { return k != PDF && k != Other }

// File is a file that a [Server] can show.
type File struct {
	// Name is relative to the folder of the server, with slashes, and Path is absolute.
	Name, Path string
	Kind       Kind
	Size       int64
	Modified   time.Time
}

const wordType = "application/vnd.openxmlformats-officedocument.wordprocessingml.document"

// sniffed is how much of a file its kind is told from.
const sniffed = 512

// kindOf returns the kind of a file and its media type. The content counts more than the
// name, because the system knows some extensions under a type that has nothing to do with
// the file. Only what a browser goes by, too, is told from the name.
func kindOf(name string, file io.ReadSeeker) (Kind, string, error) {
	head := make([]byte, sniffed)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", "", err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", "", err
	}
	named, found := typeByName(name), http.DetectContentType(head[:n])
	media := named
	if media == "" {
		media = found
	}
	is := func(kind string) bool { return strings.HasPrefix(named, kind) || strings.HasPrefix(found, kind) }
	switch {
	case isHTML(media):
		return HTML, media, nil
	case isMarkdown(media):
		return Markdown, media, nil
	case media == wordType:
		return Word, media, nil
	case found == "application/pdf":
		return PDF, found, nil
	case is("image/"):
		return Picture, media, nil
	case strings.HasPrefix(found, "text/") && !bytes.HasPrefix(head, []byte(`{\rtf`)):
		return Text, media, nil
	case is("audio/"), is("video/"), is("application/ogg"):
		return Media, media, nil
	}
	return Other, media, nil
}

// File returns what the server knows about the file that Open shows for name. It fails if
// Open would refuse the file, and it does not listen.
func (s *Server) File(name string) (File, error) {
	file, err := s.file(name)
	if err != nil {
		return File{}, fmt.Errorf("preview %q: %w", name, err)
	}
	return file, nil
}

func (s *Server) file(name string) (File, error) {
	name, opened, err := s.start(name)
	if err != nil {
		return File{}, err
	}
	defer opened.Close()
	info, err := opened.Stat()
	if err != nil {
		return File{}, plain(err)
	}
	kind, _, err := kindOf(name, opened)
	if err != nil {
		return File{}, plain(err)
	}
	return File{Name: name, Path: s.abs(name), Kind: kind, Size: info.Size(), Modified: info.ModTime()}, nil
}

// start opens the file that a page starts with.
func (s *Server) start(name string) (string, *os.File, error) {
	file, err := s.startName(name)
	if err != nil {
		return "", nil, err
	}
	opened, err := s.open(path.Dir(file), file)
	return file, opened, err
}
