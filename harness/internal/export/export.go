// Package export turns a document into a file of another type, such as a PDF.
package export

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/docx"
	"github.com/angelrdavila/muxon/harness/internal/preview"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// Format is a type of file that a document can become. It is the extension without the dot.
type Format string

const (
	PDF  Format = "pdf"
	Word Format = "docx"
)

// Name is what people call the format.
func (f Format) Name() string {
	if f == Word {
		return "Word"
	}
	return strings.ToUpper(string(f))
}

// limit bounds an export, with the start of the browser.
const limit = time.Minute

// Formats returns what a file of a kind can become.
func Formats(kind preview.Kind) []Format {
	switch kind {
	case preview.Markdown, preview.Text:
		return []Format{PDF, Word}
	case preview.HTML, preview.Word, preview.Picture:
		return []Format{PDF}
	}
	return nil
}

// FormatOf returns the format that the name of a file asks for.
func FormatOf(name string) (Format, error) {
	format := Format(strings.ToLower(strings.TrimPrefix(path.Ext(name), ".")))
	if !slices.Contains([]Format{PDF, Word}, format) {
		return "", fmt.Errorf("muxon can write .pdf and .docx files, not %q", path.Ext(name))
	}
	return format, nil
}

// File returns the content of a file of server in another format. A PDF is printed by a
// browser that opt starts, which can't reach other computers.
func File(ctx context.Context, server *preview.Server, name string, to Format, opt browser.Options) ([]byte, error) {
	file, err := server.File(name)
	if err != nil {
		return nil, err
	}
	can := Formats(file.Kind)
	if !slices.Contains(can, to) {
		if len(can) == 0 {
			return nil, fmt.Errorf("%s can't be exported, because muxon can't show what is in it", file.Name)
		}
		return nil, fmt.Errorf("%s can be exported to %s, but not to %s", file.Name, can[0].Name(), to.Name())
	}
	ctx, cancel := context.WithTimeoutCause(ctx, limit, fmt.Errorf("the export took longer than %s", limit))
	defer cancel()
	if to == Word {
		return word(server, file)
	}
	return pdf(ctx, server, file, opt)
}

func word(server *preview.Server, file preview.File) ([]byte, error) {
	text, err := server.MarkdownOf(file.Name)
	if err != nil {
		return nil, err
	}
	if file.Kind == preview.Text {
		text = codeBlock(text)
	}
	var out bytes.Buffer
	err = docx.Write(&out, []byte(text), docx.Options{
		Title: strings.TrimSuffix(path.Base(file.Name), path.Ext(file.Name)),
		Image: func(name string) ([]byte, error) { return server.Near(file.Name, name) },
	})
	return out.Bytes(), err
}

// codeBlock keeps the lines of a text as they are. The fence is longer than any in the text.
func codeBlock(text string) string {
	fence := "```"
	for strings.Contains(text, fence) {
		fence += "`"
	}
	return fence + "\n" + strings.TrimSuffix(text, "\n") + "\n" + fence + "\n"
}

func pdf(ctx context.Context, server *preview.Server, file preview.File, opt browser.Options) ([]byte, error) {
	url, err := server.OpenToPrint(file.Name)
	if err != nil {
		return nil, err
	}
	address, err := security.ParseAddress(url)
	if err != nil {
		return nil, err
	}
	opt.Visible, opt.Offline = false, true
	web := browser.New(opt)
	defer func() {
		if err := web.Close(); err != nil {
			slog.Warn("could not end the browser of an export", "err", err)
		}
	}()
	own := func(_ context.Context, to security.Address) error {
		if to.Site() != address.Site() {
			return errors.New("an export stays off the internet")
		}
		return nil
	}
	if _, err := web.Open(ctx, own, address); err != nil {
		return nil, fmt.Errorf("print to a PDF: %w", err)
	}
	return web.PDF(ctx, own)
}
