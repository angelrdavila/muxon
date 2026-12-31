package preview

import (
	"cmp"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net/http"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
)

var (
	errOutside = errors.New("the path leads out of the folder that muxon may show")
	errSecret  = errors.New(security.DenyReadMessage)
	errNotFile = errors.New("this is not a file")
	errMissing = fmt.Errorf("the file does not exist: %w", fs.ErrNotExist)
)

// webTypes are the types that a browser insists on for scripts, styles and vector images,
// and those that muxon shows. The system may know them under another name, or not at all. It
// is asked for the rest.
var webTypes = map[string]string{
	".html": "text/html", ".htm": "text/html", ".css": "text/css",
	".js": "text/javascript", ".mjs": "text/javascript", ".json": "application/json",
	".svg": "image/svg+xml", ".wasm": "application/wasm",
	".md": "text/markdown", ".markdown": "text/markdown",
}

// open opens a file for reading, if it really lies in the folder dir and is not secret.
// Both names are relative to the workspace.
//
// The checks use the name that the file has after every link, as its folder spells it.
// Otherwise a link, or another spelling on a system that ignores case, would lead to a
// file that the deny list knows by its real name.
func (s *Server) open(dir, name string) (*os.File, error) {
	if s.policy.DenyRead(name) {
		return nil, errSecret
	}
	base, err := filepath.EvalSymlinks(s.root)
	if err != nil {
		return nil, fmt.Errorf("open the workspace: %w", plain(err))
	}
	root, err := os.OpenRoot(base)
	if err != nil {
		return nil, fmt.Errorf("open the workspace: %w", plain(err))
	}
	defer root.Close()
	folder, err := realName(root, dir)
	if err != nil {
		return nil, err
	}
	file, err := realName(root, name)
	if err != nil {
		return nil, err
	}
	if folder != "." && !strings.HasPrefix(file, folder+"/") {
		return nil, errOutside
	}
	if s.policy.DenyRead(file) {
		return nil, errSecret
	}
	return openRegular(root, file)
}

// openRegular opens a file, and makes sure that it is still the one that name led to.
func openRegular(root *os.Root, name string) (*os.File, error) {
	info, err := root.Lstat(name)
	if err != nil {
		return nil, plain(err)
	}
	if !info.Mode().IsRegular() {
		return nil, errNotFile
	}
	file, err := root.Open(name)
	if err != nil {
		return nil, plain(err)
	}
	opened, err := file.Stat()
	if err != nil || !os.SameFile(info, opened) {
		file.Close()
		return nil, errMissing
	}
	return file, nil
}

// realName follows every link in name and returns where it leads, relative to root, with
// slashes and as the folders spell it.
func realName(root *os.Root, name string) (string, error) {
	// A part that its folder does not have is not there, whatever the system calls
	// the error for it. Names that the system cannot spell fall here too.
	parts := strings.Split(name, "/")
	for i := range parts {
		dir := path.Join(parts[:i]...)
		if _, err := root.Lstat(path.Join(dir, parts[i])); err != nil {
			return "", errMissing
		}
	}
	real, err := filepath.EvalSymlinks(filepath.Join(root.Name(), filepath.FromSlash(name)))
	if err != nil {
		return "", plain(err)
	}
	rel, err := filepath.Rel(root.Name(), real)
	if err != nil || !filepath.IsLocal(rel) {
		return "", errOutside
	}
	if rel == "." {
		return rel, nil
	}
	named := strings.Split(filepath.ToSlash(rel), "/")
	for i := range named {
		dir := path.Join(named[:i]...)
		info, err := root.Lstat(path.Join(dir, named[i]))
		if err != nil {
			return "", plain(err)
		}
		if i < len(named)-1 && !info.IsDir() {
			return "", errOutside
		}
		if named[i], err = spelling(root, dir, named[i], info); err != nil {
			return "", err
		}
	}
	return path.Join(named...), nil
}

// spelling returns the name that the folder dir has for a file that was found as name.
func spelling(root *os.Root, dir, name string, info fs.FileInfo) (string, error) {
	folder, err := root.Open(path.Join(".", dir))
	if err != nil {
		return "", plain(err)
	}
	defer folder.Close()
	names, err := folder.Readdirnames(-1)
	if err != nil {
		return "", plain(err)
	}
	if slices.Contains(names, name) {
		return name, nil
	}
	for _, other := range names {
		found, err := root.Lstat(path.Join(dir, other))
		if err == nil && os.SameFile(info, found) {
			return other, nil
		}
	}
	return "", errMissing
}

// plain returns an error of the system without the path, which is no business of the page.
func plain(err error) error {
	var withPath *fs.PathError
	switch {
	case errors.Is(err, fs.ErrNotExist), errors.Is(err, fs.ErrInvalid):
		// A name that the system cannot spell names no file.
		return errMissing
	case errors.As(err, &withPath):
		return withPath.Err
	default:
		return err
	}
}

// contentType returns the media type of a file by its name, or else by its first bytes.
func contentType(name string, file io.ReadSeeker) (string, error) {
	if kind := typeByName(name); kind != "" {
		return kind, nil
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return "", err
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return "", err
	}
	return http.DetectContentType(head[:n]), nil
}

// typeByName returns the media type that belongs to the extension of name, or "" if neither
// muxon nor the system knows one.
func typeByName(name string) string {
	extension := strings.ToLower(path.Ext(name))
	return cmp.Or(webTypes[extension], mime.TypeByExtension(extension))
}

func isHTML(kind string) bool { return strings.HasPrefix(kind, "text/html") }

func isMarkdown(kind string) bool { return strings.HasPrefix(kind, "text/markdown") }

// IsMarkdown reports whether a file is Markdown, by its name.
func IsMarkdown(name string) bool { return isMarkdown(typeByName(name)) }
