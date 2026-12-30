package app

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/session"
	"github.com/PLACEHOLDER/muxon/harness/internal/subproc"
)

// PicturesRefused says what happened when the server of a model took no picture.
const PicturesRefused = "The model's server refused a picture. The model gets no pictures for the rest of this session"

// openingLimit is how long the system has to say that it can't open a picture.
const openingLimit = 3 * time.Second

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

// OpenPicture shows a picture of the conversation in the program that the system has for
// pictures.
func (s *Session) OpenPicture(ctx context.Context, picture provider.Image) error {
	_, err := session.ReadPicture(s.opt.Workspace, picture.Path)
	if errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("the picture %s is gone, because its file was removed", picture.Path)
	}
	if err != nil {
		return fmt.Errorf("could not read the picture: %w", err)
	}
	file := filepath.Join(s.opt.Workspace, filepath.FromSlash(picture.Path))
	argv := []string{"xdg-open", file}
	switch runtime.GOOS {
	case "darwin":
		argv = []string{"open", file}
	case "windows":
		argv = []string{"rundll32", "url.dll,FileProtocolHandler", file}
	}
	if err := launch(ctx, argv); err != nil {
		return fmt.Errorf("could not open the picture, which is %s: %w", file, err)
	}
	return nil
}

// launch starts a program that opens something for the user. Some of them stay until the
// user closes the window, so one that is still running after a while counts as started.
func launch(ctx context.Context, argv []string) error {
	var out bytes.Buffer
	cmd := subproc.Command(context.WithoutCancel(ctx), argv[0], argv[1:]...)
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		return err
	}
	ended := make(chan error, 1)
	go func() { ended <- cmd.Wait() }()
	select {
	case err := <-ended:
		if err != nil {
			return errors.New(cmp.Or(firstLine(out.String()), err.Error()))
		}
		return nil
	case <-time.After(openingLimit):
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// describePicture is the result of a call that took pictures, in one line.
func describePicture(pictures []provider.Image, unseen bool) string {
	last := pictures[len(pictures)-1]
	text := fmt.Sprintf("%d × %d pixels", last.Width, last.Height)
	if unseen {
		text += " · not shown to the model, because its vision is off"
	}
	return text
}
