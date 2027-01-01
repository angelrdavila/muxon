package app

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/picture"
)

// ErrNoPicture means that the user copied nothing that could go with a goal.
var ErrNoPicture = errors.New("there is no picture on the clipboard")

// pastedName is the name of a picture from the clipboard, which has none of its own.
const pastedName = "Pasted picture %d"

// OnlyText reports whether pasting text into the prompt needs nothing else from the
// clipboard, so that it can be pasted at once. That is so for all but an empty text and
// the names of pictures, which some systems add to copied files.
func OnlyText(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	for line := range strings.Lines(text) {
		if namesPicture(strings.TrimSpace(line)) {
			return false
		}
	}
	return true
}

// Paste decides what the paste shortcut puts into the prompt, for a clipboard with text or
// with none. It returns either text to insert or pictures for [Session.SendPictures], and
// what is wrong with those it left out.
//
//   - Copied files win over text, which then is only their names.
//   - Other text wins over a picture, because spreadsheets and word processors also copy a
//     picture of the text. [Session.PastePictures] takes that picture.
func (s *Session) Paste(ctx context.Context, text string) (string, []Attachment, error) {
	if OnlyText(text) {
		return text, nil, nil
	}
	content, err := s.opt.Clipboard(ctx)
	if strings.TrimSpace(text) != "" {
		content.Image, content.Bitmap = nil, nil
	}
	var pictures []Attachment
	if err == nil {
		pictures, err = s.attach(ctx, content.Files, content.Image, content.Bitmap)
	}
	if len(pictures) == 0 && (strings.TrimSpace(text) != "" || text != "" && errors.Is(err, ErrNoPicture)) {
		slog.Debug("pasted as text", "err", err)
		return text, nil, nil
	}
	return "", pictures, err
}

// PastePictures returns the copied pictures or picture files, whatever text there is with
// them. The error is [ErrNoPicture] if there are none.
func (s *Session) PastePictures(ctx context.Context) ([]Attachment, error) {
	content, err := s.opt.Clipboard(ctx)
	if err != nil {
		return nil, err
	}
	return s.attach(ctx, content.Files, content.Image, content.Bitmap)
}

func (s *Session) attach(ctx context.Context, files []string, image, bitmap []byte) ([]Attachment, error) {
	var (
		read picture.Picture
		err  error
	)
	switch {
	case len(files) > 0:
		return ReadAttachments(ctx, files)
	case len(image) > 0:
		read, err = picture.Decode(image)
	case len(bitmap) > 0:
		read, err = picture.DecodeDIB(bitmap)
	default:
		return nil, ErrNoPicture
	}
	if err != nil {
		return nil, fmt.Errorf("the copied picture: %w", err)
	}
	return []Attachment{{Name: s.nameOfPasted(), Picture: read}}, nil
}

// nameOfPasted returns a name that no other picture of the chat has, also after resuming,
// so that the user can write about one of them.
func (s *Session) nameOfPasted() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, msg := range s.history {
		for _, image := range msg.Images {
			s.reserveLocked(image.Name)
		}
	}
	s.pasted++
	return fmt.Sprintf(pastedName, s.pasted)
}

// TakeOver keeps the names of pictures that were pasted in another session and now go with a
// goal of this one, so that no picture pasted here gets the same name.
func (s *Session) TakeOver(pictures []Attachment) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, each := range pictures {
		s.reserveLocked(each.Name)
	}
}

func (s *Session) reserveLocked(name string) {
	var number int
	if _, err := fmt.Sscanf(name, pastedName, &number); err == nil {
		s.pasted = max(s.pasted, number)
	}
}
