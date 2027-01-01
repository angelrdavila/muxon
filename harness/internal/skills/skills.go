// Package skills finds the skills that a session may use, and keeps the ones that a goal
// has loaded. A skill is a procedure for one kind of task, in a folder with a SKILL.md.
package skills

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"unicode/utf8"

	"gopkg.in/yaml.v3"

	"github.com/angelrdavila/muxon/harness/internal/assets"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

// BuiltIn is the Source of a skill that ships with muxon.
const BuiltIn = "built in"

const (
	skillFile    = "SKILL.md"
	maxFileBytes = 128 << 10
	maxNameRunes = 64
)

// Skill is a procedure that the model can load.
type Skill struct {
	Name string
	// Description says in one line what the skill is for.
	Description string
	// Body is the procedure, in Markdown.
	Body string
	// Source is the path of the SKILL.md, or [BuiltIn]. The path is relative to the
	// workspace for a skill of the project.
	Source string
}

// Load returns the skills that a session may use, and what is wrong with those left out.
// A skill of the project wins over one of the user with the same name, and that over a
// built-in one. They are returned in that order. The project's count only if the
// workspace is trusted.
func Load(workspaceRoot string, trusted bool) (all []Skill, problems []error) {
	return load(assets.SkillsFS, workspaceRoot, trusted)
}

func load(builtIn fs.FS, workspaceRoot string, trusted bool) (all []Skill, problems []error) {
	var libraries []library
	if trusted {
		libraries = append(libraries, library{
			files: os.DirFS(workspaceRoot), dir: ".muxon/skills",
			source: func(file string) string { return file },
		})
	}
	home, err := config.MuxonHome()
	if err != nil {
		problems = append(problems, fmt.Errorf("the user's skills: %w", err))
	} else {
		libraries = append(libraries, library{
			files: os.DirFS(home), dir: "skills",
			source: func(file string) string { return shortPath(filepath.Join(home, filepath.FromSlash(file))) },
		})
	}
	libraries = append(libraries, library{files: builtIn, dir: "skills", source: func(string) string { return BuiltIn }})

	taken := map[string]bool{}
	for _, lib := range libraries {
		found, wrong := lib.read()
		problems = append(problems, wrong...)
		for _, skill := range found {
			if !taken[key(skill.Name)] {
				taken[key(skill.Name)] = true
				all = append(all, skill)
			}
		}
	}
	return all, problems
}

// library is a folder that has one folder for each skill.
type library struct {
	files fs.FS
	dir   string
	// source turns the path of a file in files into a [Skill.Source].
	source func(file string) string
}

// read returns the skills by the name of their folder. Folders with a leading dot and
// plain files are not skills.
func (l library) read() (found []Skill, problems []error) {
	if info, err := fs.Stat(l.files, l.dir); err == nil && !info.IsDir() {
		// Some systems read a plain file as an empty folder without an error.
		return nil, []error{fmt.Errorf("%s: this is not a folder", l.source(l.dir))}
	}
	entries, err := fs.ReadDir(l.files, l.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, []error{fmt.Errorf("%s: %w", l.source(l.dir), cause(err))}
	}
	folders := map[string]string{}
	for _, entry := range entries {
		folder := path.Join(l.dir, entry.Name())
		if strings.HasPrefix(entry.Name(), ".") {
			continue
		}
		if info, err := fs.Stat(l.files, folder); err == nil && !info.IsDir() {
			continue
		}
		file := path.Join(folder, skillFile)
		skill, err := l.readSkill(file, entry.Name())
		if other, twice := folders[key(skill.Name)]; err == nil && twice {
			err = fmt.Errorf("the skill in the folder %s has the same name, %q", other, skill.Name)
		}
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", l.source(file), err))
			continue
		}
		folders[key(skill.Name)] = entry.Name()
		found = append(found, skill)
	}
	return found, problems
}

func (l library) readSkill(file, folder string) (Skill, error) {
	info, err := fs.Stat(l.files, file)
	if err != nil {
		return Skill{}, cause(err)
	}
	if !info.Mode().IsRegular() {
		return Skill{}, errors.New("not a file")
	}
	if info.Size() > maxFileBytes {
		return Skill{}, fmt.Errorf("larger than %d KiB", maxFileBytes>>10)
	}
	text, err := fs.ReadFile(l.files, file)
	if err != nil {
		return Skill{}, cause(err)
	}
	skill, err := parse(string(text))
	if err != nil {
		return Skill{}, err
	}
	skill.Name = cmp.Or(skill.Name, folder)
	if utf8.RuneCountInString(skill.Name) > maxNameRunes {
		return Skill{}, fmt.Errorf("the name is longer than %d characters", maxNameRunes)
	}
	skill.Source = l.source(file)
	return skill, nil
}

type frontMatter struct {
	Name        string `yaml:"name"`
	Description string `yaml:"description"`
}

// skillText matches a file that starts with front matter between two lines of ---.
var skillText = regexp.MustCompile(`(?s)\A---[ \t]*\n(.*?\n)??---[ \t]*(?:\n(.*))?\z`)

// parse reads the text of a SKILL.md. The name is empty if the file has none.
func parse(text string) (Skill, error) {
	text = strings.ReplaceAll(strings.TrimPrefix(text, "\ufeff"), "\r\n", "\n")
	parts := skillText.FindStringSubmatch(text)
	if parts == nil {
		return Skill{}, errors.New("it does not start with front matter: a line ---, name and description, and another line ---")
	}
	var front frontMatter
	// The empty line stands for the first ---, so that errors name the right line.
	if err := yaml.Unmarshal([]byte("\n"+parts[1]), &front); err != nil {
		return Skill{}, fmt.Errorf("its front matter is not valid: %s", oneLine(err.Error()))
	}
	skill := Skill{Name: oneLine(front.Name), Description: oneLine(front.Description), Body: strings.TrimSpace(parts[2])}
	switch {
	case skill.Description == "":
		return Skill{}, errors.New("its front matter has no description")
	case skill.Body == "":
		return Skill{}, errors.New("it has no text after the front matter")
	}
	return skill, nil
}

func oneLine(text string) string { return strings.Join(strings.Fields(text), " ") }

// key is what two names have in common when they mean the same skill.
func key(name string) string { return strings.ToLower(oneLine(name)) }

// cause leaves out the path of err, because the message has a better one.
func cause(err error) error {
	var pathErr *fs.PathError
	if errors.As(err, &pathErr) {
		return pathErr.Err
	}
	return err
}

// shortPath writes ~ for the user's home folder.
func shortPath(name string) string {
	home, err := os.UserHomeDir()
	if err != nil {
		return name
	}
	below, err := filepath.Rel(home, name)
	if err != nil || !filepath.IsLocal(below) {
		return name
	}
	return filepath.Join("~", below)
}

// names lists skills for a message.
func names(all []Skill) string {
	const shown = 40
	list := make([]string, 0, len(all))
	for _, skill := range all {
		list = append(list, skill.Name)
	}
	slices.Sort(list)
	if more := len(list) - shown; more > 0 {
		list = append(list[:shown], fmt.Sprintf("and %d more", more))
	}
	return strings.Join(list, ", ")
}
