package ui

import (
	"bytes"
	"errors"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/fluidui"
	"github.com/wailsapp/wails/v3/pkg/fluidui/lucide"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// attachments are the pictures that go with the next goal, shown above the prompt. Its
// fields belong to the UI thread.
type attachments struct {
	c     *chatView
	items []attachment
	// added counts the pictures for their IDs, and reading those that are not ready yet.
	added, reading int
	any            *fluidui.Property[bool]
}

type attachment struct {
	id string
	app.Attachment
	look *fluidui.Bitmap
}

func newAttachments(c *chatView) *attachments {
	return &attachments{c: c, any: fluidui.NewProperty(false)}
}

func (a *attachments) element() fluidui.Element {
	return fluidui.FlexRow().ID("attachments").Wrap().Gap(8).BindVisible(a.any)
}

func (a *attachments) button() fluidui.Element {
	options := []fluidui.SelectOption{{Value: "pictures", Label: "Add pictures", Icons: fluidui.IconSlots{Leading: lucide.ImagePlus}}}
	does := "Add pictures"
	if !a.c.session.NoProject() {
		options = append(options, fluidui.SelectOption{Value: "design", Label: "Write or update the design file", Icons: fluidui.IconSlots{Leading: lucide.Palette}})
		does += " or write the project design file"
	}
	return fluidui.NewDropdownMenu("", fluidui.DropdownMenuProps{
		Options: options,
		OnAction: func(action string) {
			switch action {
			case "pictures":
				a.choose()
			case "design":
				a.c.design.start()
			}
		},
	}).ID("attach").AccessibleName(does).Icon("plus").
		Variant(fluidui.Ghost).Small().WithTooltip(does + ". You can also paste pictures, or drop them on the window")
}

// choose lets the user pick pictures in the dialog of the system.
func (a *attachments) choose() {
	c := a.c
	go func() {
		files, err := c.w.pickFiles()
		if err != nil {
			c.w.report("Choose pictures", err)
			return
		}
		c.post(func() { a.add(files) })
	}()
}

// add reads the pictures in files, which takes a moment for large ones.
func (a *attachments) add(files []string) {
	if len(files) == 0 {
		return
	}
	a.load("Add pictures", func() ([]app.Attachment, error) { return app.ReadAttachments(a.c.ctx, files) })
}

// load shows the pictures that read returns, and what is wrong with the others. It calls
// read on another goroutine.
func (a *attachments) load(action string, read func() ([]app.Attachment, error)) {
	a.reading++
	a.c.background(func() {
		type ready struct {
			app.Attachment
			look *fluidui.Bitmap
		}
		pictures, err := read()
		problems := []error{err}
		var all []ready
		for _, picture := range pictures {
			look, err := fluidui.DecodeBitmap(bytes.NewReader(picture.PNG))
			if err != nil {
				problems = append(problems, err)
				continue
			}
			all = append(all, ready{picture, look})
		}
		a.c.post(func() {
			a.reading--
			for _, each := range all {
				if len(a.items) == app.MaxPictures {
					if !errors.Is(err, app.ErrTooManyPictures) {
						problems = append(problems, app.ErrTooManyPictures)
					}
					break
				}
				a.show(each.Attachment, each.look)
			}
			a.c.w.report(action, errors.Join(problems...))
		})
	})
}

func (a *attachments) show(picture app.Attachment, look *fluidui.Bitmap) {
	a.added++
	item := attachment{id: fmt.Sprintf("attachment-%d", a.added), Attachment: picture, look: look}
	a.items = append(a.items, item)
	a.any.Set(true)
	a.c.w.report("Add pictures", a.c.w.ui.AddChildTree("attachments", fluidui.NewAttachment(picture.Name, fluidui.AttachmentProps{
		Description: fmt.Sprintf("%d × %d pixels", picture.Width, picture.Height), Image: look,
		OnRemove: func() { a.remove(item.id) },
	}).ID(item.id).AccessibleName("Picture "+picture.Name)))
}

func (a *attachments) remove(id string) {
	for i, item := range a.items {
		if item.id == id {
			a.items = append(a.items[:i:i], a.items[i+1:]...)
			a.c.w.report("Remove a picture", a.c.w.ui.RemoveTree(id))
			break
		}
	}
	a.any.Set(len(a.items) > 0)
	forgetRemoved(a.c.w.ui)
}

func (a *attachments) clear() {
	for len(a.items) > 0 {
		a.remove(a.items[0].id)
	}
}

func (a *attachments) pictures() []app.Attachment { return picturesOf(a.items) }

func picturesOf(items []attachment) []app.Attachment {
	var all []app.Attachment
	for _, item := range items {
		all = append(all, item.Attachment)
	}
	return all
}

// attach adds dropped pictures to the prompt of the open session.
func (w *Window) attachFiles(files []string) {
	if w.chat == nil {
		w.report("Add pictures", errors.New("open a project first, then drop the pictures"))
		return
	}
	w.showChat()
	w.chat.attachments.add(files)
}

// goalPictures are the buttons that open the pictures of a goal.
func (c *chatView) goalPictures(row string, pictures []provider.Image) []fluidui.Element {
	var buttons []fluidui.Element
	for i, picture := range pictures {
		buttons = append(buttons, fluidui.Button(picture.Name).Icon("image").ID(fmt.Sprintf("%s-picture-%d", row, i)).
			AccessibleName("Open the picture "+app.DescribeAttached(picture)).Variant(fluidui.Outline).Small().MaxWidth(fluidui.Px(280)).
			OnClick(func() { c.openPicture(picture) }))
	}
	return buttons
}
