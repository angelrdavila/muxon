// Package chatdir says where muxon keeps the folders of chats without a project. It only knows
// paths, so that packages below app can keep such a folder apart from what is around it.
package chatdir

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/incognito"
)

const name = "chats"

// Root returns the folder that all of them are in except those of [incognito], without links. It need not exist. A link or
// a file in its place is an error, because muxon deletes folders in it.
func Root() (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	if home, err = filepath.Abs(home); err != nil {
		return "", err
	}
	if resolved, err := filepath.EvalSymlinks(home); err == nil {
		home = resolved
	}
	root := filepath.Join(home, name)
	if info, err := os.Lstat(root); err == nil && !info.IsDir() {
		return "", fmt.Errorf("%s is a link or a file, not a folder, so muxon keeps no chats there", root)
	}
	return root, nil
}

// Of returns the folder of the chat that path is in, or "" if it is in none. Path must have no
// links.
func Of(path string) string {
	if chat := incognito.Of(path); chat != "" {
		return chat
	}
	root, err := Root()
	if err != nil {
		return ""
	}
	rel, err := filepath.Rel(root, path)
	if err != nil || rel == "." || !filepath.IsLocal(rel) {
		return ""
	}
	first, _, _ := strings.Cut(rel, string(filepath.Separator))
	return filepath.Join(root, first)
}

// Contains reports whether path, by whatever name, is [Root], in it or in an incognito chat.
func Contains(path string) bool {
	path, err := filepath.Abs(path)
	if err != nil {
		return false
	}
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		path = resolved
	}
	if incognito.Of(path) != "" {
		return true
	}
	root, err := Root()
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}
