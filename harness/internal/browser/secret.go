package browser

import (
	"context"
	"errors"
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

// Field is where a secret would be typed.
type Field struct {
	// Name is what the page calls the field, such as `textbox "Password"`.
	Name string
	// Site is the site of the document that has the field. That can be a frame, and then Page
	// is the site of the page around it, or empty when it has none.
	Site security.Address
	Page string
}

// Unlock returns the secret for a field, or an error when it must not be typed there. It must
// return when ctx ends.
type Unlock func(ctx context.Context, field Field) (secret.Value, error)

// TypeSecret is [Browser.Type] with a secret, which unlock gives for the field that ref names.
func (b *Browser) TypeSecret(ctx context.Context, approve Approve, ref, key string, unlock Unlock) (View, error) {
	return b.typeWith(ctx, approve, ref, key, func(el *element) error { return el.fillSecret(unlock) })
}

// fillSecret replaces the text of a field by a secret. Everything happens in one document: the
// browser says which site it is from, and when the frame has gone elsewhere since, the call
// fails. Keys would go to whatever has the focus, which another frame can take.
func (el *element) fillSecret(unlock Unlock) error {
	home, err := el.ask("home")
	if err != nil {
		return err
	}
	site, err := security.ParseAddress(siteOf(home.Origin))
	if err != nil {
		return el.fail("is on a page without a site of its own, so no secret can be typed into it")
	}
	name, _ := el.line.show()
	t, _ := el.a.e.current()
	el.a.limit.pause()
	value, err := unlock(el.a.ctx, Field{Name: name, Site: site, Page: siteOf(t.address())})
	el.a.limit.resume()
	if err != nil {
		return err
	}
	_, err = el.ask("enter", value.Reveal())
	return err
}

// hide returns a text of the document without the values of the user's secrets, and remembers
// whether it had any.
func (d *document) hide(text string) string {
	masked := mask.Text(text)
	d.secret = d.secret || masked != text
	return masked
}

// showsSecret reports whether the document or a frame in it has the value of a secret.
func (d *document) showsSecret() bool {
	if d.secret {
		return true
	}
	for _, frame := range d.frames {
		if frame.showsSecret() {
			return true
		}
	}
	return false
}

// picturable returns nil when nothing on the page has to stay out of a picture.
func (a *action) picturable(r *refs) error {
	if !mask.Any() {
		return nil
	}
	t, err := a.ready()
	if err != nil {
		return err
	}
	now, err := a.look(t, r)
	if err != nil {
		return fmt.Errorf("took no picture, because the page could not be checked for secrets of the user: %w", err)
	}
	if now.root.doc.showsSecret() {
		return errors.New("took no picture, because the page shows a secret of the user, and that can't be hidden in a picture. read returns the page without it")
	}
	return nil
}
