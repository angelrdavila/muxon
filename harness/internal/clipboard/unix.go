package clipboard

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"slices"
	"strings"
)

// tool is a program that reads the clipboard of a Unix desktop.
type tool struct {
	name string
	// pack is what the user has to install for it.
	pack string
	// kinds lists the kinds of content there are, and take gets the one that is added to it.
	kinds, take []string
}

var (
	waylandTool = tool{"wl-paste", "wl-clipboard", []string{"--list-types"}, []string{"--no-newline", "--type"}}
	x11Tool     = tool{"xclip", "xclip", []string{"-selection", "clipboard", "-o", "-t", "TARGETS"}, []string{"-selection", "clipboard", "-o", "-t"}}
)

// readUnix reads the clipboard of a Wayland or X11 desktop. Over SSH that works where the
// connection forwards the screen of the user.
func readUnix(ctx context.Context, getenv func(string) string, remote bool) (Content, error) {
	var tools []tool
	if getenv("WAYLAND_DISPLAY") != "" {
		tools = append(tools, waylandTool)
	}
	if getenv("DISPLAY") != "" {
		tools = append(tools, x11Tool)
	}
	if len(tools) == 0 {
		if remote {
			return Content{}, errRemote
		}
		return Content{}, errors.New("there is no desktop here, so there is no clipboard. Write the full path of the picture in your goal")
	}
	var missing []string
	for _, each := range tools {
		if _, err := exec.LookPath(each.name); err == nil {
			return each.read(ctx)
		}
		missing = append(missing, each.pack)
	}
	return Content{}, errors.New("to paste pictures, install " + strings.Join(missing, " or "))
}

func (t tool) read(ctx context.Context) (Content, error) {
	listed, err := output(ctx, append([]string{t.name}, t.kinds...)...)
	if err != nil {
		return Content{}, err
	}
	kinds := strings.Fields(string(listed))
	get := func(kind string) ([]byte, error) {
		return output(ctx, slices.Concat([]string{t.name}, t.take, []string{kind})...)
	}
	if slices.Contains(kinds, "text/uri-list") {
		list, err := get("text/uri-list")
		if err != nil {
			return Content{}, err
		}
		if files := filesIn(string(list)); len(files) > 0 {
			return Content{Files: files}, nil
		}
	}
	kind := pictureKind(kinds)
	if kind == "" {
		return Content{}, nil
	}
	image, err := get(kind)
	return Content{Image: image}, err
}

// pictureKind returns the kind to ask for a picture, or "". Programs offer a picture in
// many, and not every one is a kind that muxon reads.
func pictureKind(kinds []string) string {
	for _, known := range []string{"image/png", "image/bmp", "image/tiff", "image/webp", "image/jpeg", "image/gif"} {
		if slices.Contains(kinds, known) {
			return known
		}
	}
	for _, kind := range kinds {
		if strings.HasPrefix(kind, "image/") {
			return kind
		}
	}
	return ""
}

// filesIn returns the files of this computer in a list of addresses.
func filesIn(list string) []string {
	var files []string
	for line := range strings.Lines(list) {
		address, err := url.Parse(strings.TrimSpace(line))
		if err == nil && address.Scheme == "file" && (address.Host == "" || address.Host == "localhost") && address.Path != "" {
			files = append(files, address.Path)
		}
	}
	return files
}
