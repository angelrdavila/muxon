package browser

import (
	"context"
	"errors"
	"fmt"

	"github.com/chromedp/cdproto/page"
)

// PDF prints the current page. The page can say in its style how large the paper is.
func (b *Browser) PDF(ctx context.Context, approve Approve) ([]byte, error) {
	var printed []byte
	_, err := b.use(ctx, approve, func(a *action, t sight) (View, error) {
		yes := true
		answer, err := call(a.ctx, a.e.conn, t.session, page.PrintToPDF, page.PrintToPDFParams{
			PrintBackground: &yes, PreferCSSPageSize: &yes, GenerateTaggedPDF: &yes, GenerateDocumentOutline: &yes,
		})
		switch {
		case err == nil:
		case a.ctx.Err() != nil || a.e.over():
			return View{}, a.failed(err)
		default:
			return View{}, err
		}
		printed = answer.Data
		return View{}, nil
	})
	if err != nil {
		return nil, fmt.Errorf("print to a PDF: %w", err)
	}
	if len(printed) == 0 {
		return nil, errors.New("the browser printed nothing")
	}
	return printed, nil
}
