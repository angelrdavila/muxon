package contextengine

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// defaultDesignFile is where the design file is when the settings name no other place.
const defaultDesignFile = "DESIGN.md"

// Design is the file that says how a project looks.
type Design struct {
	// Path is relative to the workspace, with slashes.
	Path   string
	Exists bool
}

// FindDesign returns the design file of a workspace: DESIGN.md, or the one that the
// settings name. The settings of the project count only if the workspace is trusted. An
// error says why the file can't be used. If the settings name such a file, DESIGN.md is
// returned with the error.
func FindDesign(workspaceRoot string, trusted bool) (Design, error) {
	settings := config.LoadUserEffective()
	if trusted {
		settings, _ = config.LoadEffective(workspaceRoot)
	}
	named := cmp.Or(settings.DesignFile, defaultDesignFile)
	design, err := lookUpDesign(workspaceRoot, named)
	if err == nil || named == defaultDesignFile {
		return design, err
	}
	design, _ = lookUpDesign(workspaceRoot, defaultDesignFile)
	return design, fmt.Errorf("[design] file: %w", err)
}

func lookUpDesign(workspaceRoot, name string) (Design, error) {
	design := Design{Path: filepath.ToSlash(filepath.Clean(name))}
	if security.NewPolicy().DenyRead(design.Path) {
		return design, fmt.Errorf("%s: %s", name, security.DenyReadMessage)
	}
	abs, err := tools.ResolvePath(workspaceRoot, name)
	if err != nil {
		return design, err
	}
	info, err := os.Stat(abs)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return design, nil
	case err != nil:
		return design, err
	case !info.Mode().IsRegular():
		return design, fmt.Errorf("%s is not a file", name)
	}
	design.Exists = true
	return design, nil
}

// designNote tells the model about the design file. The model reads the file itself when
// it needs it, so the prompt stays small.
func designNote(file string) string {
	if file == "" {
		return ""
	}
	return file + " says how this project looks. Read it before you change or mock up something that the user sees.\n\n"
}

// mockupNote tells the model what the user is looking at. Its instructions for mock-ups
// ended with the goal that made this one.
func mockupNote(file string, library []skills.Skill) string {
	if file == "" {
		return ""
	}
	load := ""
	if slices.ContainsFunc(library, func(s skills.Skill) bool { return s.Name == mockup.Skill }) {
		load = "load the skill " + mockup.Skill + ", "
	}
	return "The user is looking at your mock-up " + file + ". If they want a change to it, " + load + "edit the files in its folder and call preview again. Change the project's own code only if they ask for that.\n\n"
}
