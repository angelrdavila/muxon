package preview

import (
	"bytes"
	_ "embed"
	"html/template"

	"github.com/yuin/goldmark"
	"github.com/yuin/goldmark/extension"
	"github.com/yuin/goldmark/parser"
	"github.com/yuin/goldmark/renderer/html"
)

var (
	//go:embed markdown.html
	markdownSource   string
	markdownTemplate = template.Must(template.New("markdown").Parse(markdownSource))

	// markdown keeps the HTML in a file, because the page has the limits of any other page.
	markdown = goldmark.New(
		goldmark.WithExtensions(extension.GFM),
		goldmark.WithParserOptions(parser.WithAutoHeadingID()),
		goldmark.WithRendererOptions(html.WithUnsafe()),
	)
)

// markdownPage returns the HTML page that shows a Markdown file.
func markdownPage(name string, source []byte) ([]byte, error) {
	var body, page bytes.Buffer
	if err := markdown.Convert(source, &body); err != nil {
		return nil, err
	}
	err := markdownTemplate.Execute(&page, map[string]any{"File": name, "Body": template.HTML(body.String())}) //nolint:gosec // G203: the sandbox of the page holds it
	return page.Bytes(), err
}
