package app

import (
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

// PicturesRefused says what happened when the server of a model took no picture.
const PicturesRefused = "The model's server refused a picture. The model gets no pictures for the rest of this session"

// PicturesUnseen says what happened when a model that is not known to see pictures got some
// from the user.
const PicturesUnseen = "The model did not get your pictures, because it isn't known to see any. Choose another model and send them again. If this one does see pictures, set its vision to true in ~/.muxon/catalog.json"

// Pictures returns the pictures that tools took in the conversation, the newest first.
func (s *Session) Pictures() []provider.Image {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []provider.Image
	for _, ev := range slices.Backward(s.events) {
		if act, ok := ev.(ToolActivity); ok {
			images := slices.Clone(act.Images)
			slices.Reverse(images)
			all = append(all, images...)
		}
	}
	return all
}

// PictureName is a short name for a picture. It is unique in its session.
func PictureName(picture provider.Image) string {
	return strings.TrimSuffix(path.Base(picture.Path), path.Ext(picture.Path))
}

// OpenPicture shows a picture of the conversation in the program that the user has for
// pictures.
func (s *Session) OpenPicture(picture provider.Image) error {
	_, err := session.ReadPicture(s.opt.Workspace, picture.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the picture %s is gone, because its file was removed", picture.Path)
	}
	if err != nil {
		return fmt.Errorf("could not read the picture: %w", err)
	}
	file := filepath.Join(s.opt.Workspace, filepath.FromSlash(picture.Path))
	if err := subproc.OpenFile(file); err != nil {
		return fmt.Errorf("could not open the picture, which is %s: %w", file, err)
	}
	return nil
}

// describePicture is the result of a call that took pictures, in one line.
func describePicture(pictures []provider.Image, unseen bool) string {
	last := pictures[len(pictures)-1]
	return fmt.Sprintf("%d × %d pixels", last.Width, last.Height) + unseenNote(unseen)
}

func unseenNote(unseen bool) string {
	if unseen {
		return " · not shown to the model, because its vision is off"
	}
	return ""
}
