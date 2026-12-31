//go:build !windows

package subproc

import (
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

// isProgram reports whether a file may be run and could be a program by its content. On some
// disks every file may be run, so a picture there is still a picture. A desktop entry names a
// command, whether it may be run or not.
func isProgram(path string) (bool, error) {
	if filepath.Ext(path) == ".desktop" {
		return true, nil
	}
	file, err := os.Open(path)
	if err != nil {
		return false, err
	}
	defer file.Close()
	info, err := file.Stat()
	if err != nil || info.IsDir() || info.Mode().Perm()&0o111 == 0 {
		return false, err
	}
	head := make([]byte, 512)
	n, err := io.ReadFull(file, head)
	if err != nil && !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) {
		return false, err
	}
	kind := http.DetectContentType(head[:n])
	return kind == "application/octet-stream" || strings.HasPrefix(kind, "text/plain"), nil
}
