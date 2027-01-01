package app

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"mime"
	"net/url"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/picture"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

// MaxPictures is how many pictures can go with a goal.
const MaxPictures = director.MaxGoalPictures

// Attachment is a picture that the user gives to a goal.
type Attachment struct {
	// Name is the name of its file, and File the whole path. A picture that was pasted has a
	// name of its own and no File.
	Name, File string
	picture.Picture
}

// ReadAttachment reads the picture in a file, for [Session.SendPictures]. It can take a
// second for a large one.
func ReadAttachment(file string) (Attachment, error) {
	name := filepath.Base(file)
	read, err := picture.Read(file)
	if err != nil {
		return Attachment{}, fmt.Errorf("%s: %w", name, err)
	}
	return Attachment{Name: name, File: filepath.Clean(file), Picture: read}, nil
}

// ErrTooManyPictures means that some were left out because of [MaxPictures].
var ErrTooManyPictures = fmt.Errorf("at most %d pictures go with a goal", MaxPictures)

// ReadAttachments reads the pictures in files, up to [MaxPictures] of them. The error says
// what is wrong with the others.
func ReadAttachments(ctx context.Context, files []string) ([]Attachment, error) {
	var (
		pictures []Attachment
		problems []error
	)
	for _, file := range files[:min(len(files), MaxPictures)] {
		if ctx.Err() != nil {
			return pictures, ctx.Err()
		}
		picture, err := ReadAttachment(file)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		pictures = append(pictures, picture)
	}
	if len(files) > MaxPictures {
		problems = append(problems, ErrTooManyPictures)
	}
	return pictures, errors.Join(problems...)
}

// GoalPictures is sent after the [GoalStarted] of a goal that has pictures of the user.
type GoalPictures struct {
	Images []provider.Image
	// Problems say which pictures were left out, and why.
	Problems []string
}

func (GoalPictures) sessionEvent() {}

// DescribeAttached is the name and the size of a picture of the user.
func DescribeAttached(image provider.Image) string {
	return fmt.Sprintf("%s · %d × %d pixels", image.Name, image.Width, image.Height)
}

// takePictures saves the pictures that go with a goal: those that the user attached, and
// those whose whole path is in the text, which is what a terminal makes of a dropped file.
func (s *Session) takePictures(text string, attached []Attachment) []provider.Image {
	found, problems := picturesIn(text, attached)
	all := slices.Concat(attached, found)
	if len(all) > MaxPictures {
		problems = append(problems, fmt.Sprintf("only the first %d of %d pictures go with a goal", MaxPictures, len(all)))
		all = all[:MaxPictures]
	}
	var images []provider.Image
	for _, each := range all {
		path, err := session.SavePicture(s.opt.Workspace, s.opt.ID, each.PNG)
		if err != nil {
			problems = append(problems, fmt.Sprintf("%s: could not save it: %v", each.Name, err))
			continue
		}
		images = append(images, provider.Image{Path: path, Name: each.Name, MediaType: "image/png", Width: each.Width, Height: each.Height})
	}
	if len(images)+len(problems) > 0 {
		s.emit(GoalPictures{Images: images, Problems: problems})
	}
	return images
}

// picturesIn reads the pictures whose whole path is in text, without those in known. A
// path of anything else is only text, so it is a problem only if it names a picture.
func picturesIn(text string, known []Attachment) (found []Attachment, problems []string) {
	seen := map[string]bool{}
	for _, each := range known {
		seen[each.File] = true
	}
	for _, word := range splitWords(text, runtime.GOOS != "windows") {
		file := pathIn(word)
		if file == "" || seen[file] {
			continue
		}
		seen[file] = true
		named := namesPicture(file)
		if onOtherComputer(file) {
			if named {
				problems = append(problems, file+": it is on another computer. Copy it to this one first")
			}
			continue
		}
		info, err := os.Stat(file)
		if err != nil || !info.Mode().IsRegular() {
			continue
		}
		read, err := ReadAttachment(file)
		var unreadable *fs.PathError
		switch {
		case err == nil:
			found = append(found, read)
		case named || !errors.Is(err, picture.ErrFormat) && !errors.As(err, &unreadable):
			problems = append(problems, err.Error())
		}
	}
	return found, problems
}

// namesPicture reports whether a file has the name of a picture.
func namesPicture(file string) bool {
	return strings.HasPrefix(mime.TypeByExtension(strings.ToLower(filepath.Ext(file))), "image/")
}

// onOtherComputer reports whether Windows would connect to a server to open file, and
// sign in there. Text that the user only pasted must not cause that.
func onOtherComputer(file string) bool { return len(filepath.VolumeName(file)) > 2 }

// pathIn returns the whole path that a word is, or "". The word can be a file address, and
// end with punctuation when there is no file with that in its name.
func pathIn(word string) string {
	if strings.HasPrefix(word, "file://") {
		address, err := url.Parse(word)
		if err != nil || address.Host != "" && address.Host != "localhost" {
			return ""
		}
		word = address.Path
		if runtime.GOOS == "windows" {
			word = strings.TrimPrefix(word, "/")
		}
	}
	word = strings.TrimLeft(word, "([{<")
	if !filepath.IsAbs(word) {
		return ""
	}
	if trimmed := strings.TrimRight(word, ".,;:!?)]}>"); trimmed != word && !onOtherComputer(word) {
		if _, err := os.Stat(word); err != nil {
			word = trimmed
		}
	}
	return filepath.Clean(word)
}

// splitWords splits text at spaces the way a shell does, because terminals quote a dropped path
// for one. A quote counts only at the start of a word and with its partner, so that the
// apostrophes of a sentence are only text. A backslash keeps the next character if escapes
// is set.
func splitWords(text string, escapes bool) []string {
	var all []string
	for text = strings.TrimSpace(text); text != ""; text = strings.TrimSpace(text) {
		var word strings.Builder
		quoted := false
		at := 0
		for at < len(text) && !strings.ContainsRune(" \t\r\n", rune(text[at])) {
			c := text[at]
			if (c == '\'' || c == '"') && (at == 0 || quoted) {
				if end := strings.IndexByte(text[at+1:], c); end >= 0 {
					word.WriteString(text[at+1 : at+1+end])
					at += end + 2
					quoted = true
					continue
				}
			}
			if c == '\\' && escapes && at+1 < len(text) {
				at++
				c = text[at]
			}
			word.WriteByte(c)
			at++
		}
		all = append(all, word.String())
		text = text[at:]
	}
	return all
}
