package llamacpp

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

	"github.com/angelrdavila/muxon/harness/internal/config"
)

const modelExt = ".gguf"

// maxEntries bounds a search for models, so that a whole disk does not block muxon.
const maxEntries = 200_000

// DefaultContext is the context window that a model gets when catalog.json has no other. A
// larger one takes graphics memory from the model itself.
const DefaultContext = 32768

// Model is a model that [Engine] can run.
type Model struct {
	// Name is how the user and the server call it.
	Name string
	// Path is its file, or the first one if it has several. Size counts them all.
	Path string
	Size int64
	// Context is the context window it runs with, in tokens.
	Context int
	// Tools is set when the model was made to call tools, and Vision when it sees pictures.
	Tools, Vision bool

	projector string
}

// Entry is something that the user added.
type Entry struct {
	// Name is what [Engine.Remove] takes: the path of a file or folder of the user, or the
	// name of a model that muxon downloaded.
	Name string
	// Address is set for the address of a server, which is used instead of the other entries.
	Address    bool
	Downloaded bool
	Size       int64
	// Models are the names of its models.
	Models []string
	// Err says what muxon can't use.
	Err error

	files []string
}

// Inventory is everything that the user added.
type Inventory struct {
	Models  []Model
	Entries []Entry
}

// Inventory looks for the models of the provider. It reads the files each time, so it finds
// what the user put in a folder since.
func (e *Engine) Inventory() (Inventory, error) {
	if e.provider == speechEngine {
		return speechInventory()
	}
	manifest, err := config.LoadMergedManifest()
	if err != nil {
		return Inventory{}, err
	}
	root, err := folder("models")
	if err != nil {
		return Inventory{}, err
	}
	def := manifest.Providers[e.provider]
	var out Inventory
	if def.BaseURL != "" {
		out.add(Entry{Name: def.BaseURL, Address: true})
	}
	if _, err := os.Stat(root); err == nil {
		found, models := scanPath(root)
		for _, model := range models {
			entry := Entry{Downloaded: true, Size: model.Size, Models: []string{model.Name}, files: partsOnDisk(model.Path)}
			if model.projector != "" && !slices.ContainsFunc(models, func(m Model) bool { return m.Path != model.Path && m.projector == model.projector }) {
				entry.files = append(entry.files, model.projector)
			}
			out.add(entry, model)
		}
		if found.Err != nil && !errors.Is(found.Err, errNoModels) {
			out.add(Entry{Name: root, Err: found.Err})
		}
	}
	for _, path := range def.ModelPaths {
		entry, models := scanPath(path)
		out.add(entry, models...)
	}
	for i := range out.Models {
		out.Models[i].Context = e.context(manifest, out.Models[i])
	}
	return out, nil
}

// context returns the window that the user set for a model in catalog.json, or else the
// usual one. It is never longer than what the model was trained on.
func (e *Engine) context(manifest *config.Manifest, model Model) int {
	window := DefaultContext
	for _, known := range manifest.Models {
		if known.Provider == e.provider && known.Model == model.Name {
			window = known.Capabilities.ContextWindow
		}
	}
	if model.Context > 0 {
		window = min(window, model.Context)
	}
	return window
}

// add adds an entry and its models, each with a name that no other model has.
func (v *Inventory) add(entry Entry, models ...Model) {
	entry.Models = nil
	for _, model := range models {
		if v.has(model.Path) {
			continue
		}
		model.Name = v.unused(model)
		v.Models = append(v.Models, model)
		entry.Models = append(entry.Models, model.Name)
	}
	if entry.Downloaded && len(entry.Models) > 0 {
		entry.Name = entry.Models[0]
	}
	v.Entries = append(v.Entries, entry)
}

func (v *Inventory) has(path string) bool {
	return slices.ContainsFunc(v.Models, func(m Model) bool { return m.Path == path })
}

func (v *Inventory) unused(model Model) string {
	taken := func(name string) bool {
		return slices.ContainsFunc(v.Models, func(m Model) bool { return strings.EqualFold(m.Name, name) })
	}
	if !taken(model.Name) {
		return model.Name
	}
	longer := safeName(filepath.Base(filepath.Dir(model.Path))) + "/" + model.Name
	name := longer
	for n := 2; taken(name); n++ {
		name = fmt.Sprintf("%s-%d", longer, n)
	}
	return name
}

// within returns the names of the models in a file or folder.
func (v Inventory) within(path string) []string {
	var names []string
	for _, model := range v.Models {
		if model.Path == path || inside(path, model.Path) {
			names = append(names, model.Name)
		}
	}
	return names
}

func (v Inventory) entry(name string) (Entry, error) {
	name = strings.TrimSpace(name)
	path, err := localPath(name)
	if err != nil {
		path = name
	}
	for _, entry := range v.Entries {
		if entry.Name == name || !entry.Downloaded && entry.Name == path {
			return entry, nil
		}
	}
	for _, entry := range v.Entries {
		if !slices.ContainsFunc(entry.Models, func(m string) bool { return strings.EqualFold(m, name) }) {
			continue
		}
		if len(entry.Models) > 1 {
			return Entry{}, fmt.Errorf("%s is in a folder that you added; remove the folder: %s", name, entry.Name)
		}
		return entry, nil
	}
	return Entry{}, fmt.Errorf("%s is not one of the models or folders that you added", name)
}

var errNoModels = errors.New("no " + modelExt + " model files")

// scanPath finds the models in a file or folder.
func scanPath(root string) (Entry, []Model) {
	entry := Entry{Name: root}
	files, err := modelFiles(root)
	if err != nil {
		entry.Err = err
		return entry, nil
	}
	var problems []error
	kinds := map[string]kind{}
	files = slices.DeleteFunc(files, func(f file) bool {
		data, err := readMetadata(f.path)
		if err != nil {
			problems = append(problems, fmt.Errorf("%s: %w", f.path, err))
			return true
		}
		kinds[f.path] = cmp.Or(kindOfName(f.path), kindOf(data))
		return false
	})
	var models []Model
	for _, b := range bundles(files, func(f file) kind { return kinds[f.path] }) {
		model := Model{Name: b.name, Path: b.files[0].path, Size: b.size()}
		if b.projector != nil {
			model.projector, model.Vision = b.projector.path, true
		}
		if at := strings.IndexAny(model.Path+model.projector, ";#\r\n"); at >= 0 {
			problems = append(problems, fmt.Errorf("%s: llama.cpp can't open a path with %q; rename it", model.Path, (model.Path + model.projector)[at]))
			continue
		}
		data, err := readMetadata(model.Path)
		if err != nil {
			problems = append(problems, err)
			continue
		}
		model.Context, model.Tools = data.context, data.tools
		models = append(models, model)
		entry.Size += model.Size
	}
	if len(models) == 0 && len(problems) == 0 {
		problems = append(problems, fmt.Errorf("%s: %w", root, errNoModels))
	}
	entry.Err = errors.Join(problems...)
	return entry, models
}

// modelFiles returns the model files at root, which is a file or a folder.
func modelFiles(root string) ([]file, error) {
	info, err := os.Stat(root)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return partsBeside(root)
	}
	var out []file
	seen := 0
	err = filepath.WalkDir(root, func(path string, entry fs.DirEntry, err error) error {
		if seen++; seen > maxEntries {
			return fmt.Errorf("%s has too many files; choose the folder that has the models", root)
		}
		if err != nil {
			if path == root {
				return err
			}
			return nil
		}
		if entry.IsDir() || !strings.EqualFold(filepath.Ext(path), modelExt) {
			return nil
		}
		if info, err := os.Stat(path); err == nil && info.Mode().IsRegular() {
			out = append(out, file{path: path, size: info.Size()})
		}
		return nil
	})
	return out, err
}

// partsBeside returns the file at path, the other parts of the same model, and the files
// beside it that may let it see pictures.
func partsBeside(path string) ([]file, error) {
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil {
		return nil, err
	}
	name, _ := splitPart(stem(path))
	var out []file
	for _, entry := range entries {
		other := filepath.Join(filepath.Dir(path), entry.Name())
		part, _ := splitPart(stem(other))
		wanted := entry.Name() == filepath.Base(path)
		if !wanted && (!strings.EqualFold(filepath.Ext(other), modelExt) || part != name && kindOfName(other) != kindProjector) {
			continue
		}
		if info, err := os.Stat(other); err == nil && info.Mode().IsRegular() {
			out = append(out, file{path: other, size: info.Size()})
		}
	}
	return out, nil
}

// partsOnDisk returns every file of the model whose first file is path.
func partsOnDisk(path string) []string {
	files, err := partsBeside(path)
	if err != nil {
		return []string{path}
	}
	var out []string
	for _, f := range files {
		if kindOfName(f.path) == kindModel {
			out = append(out, f.path)
		}
	}
	return out
}

// file is one file of a model, on this computer or at a link.
type file struct {
	path string
	size int64
	// sha256 is empty when nobody knows it.
	sha256 string
}

// bundle is a model: its files, and the one that lets it see pictures.
type bundle struct {
	name      string
	files     []file
	projector *file
}

func (b bundle) size() int64 {
	var n int64
	for _, f := range b.files {
		n += f.size
	}
	if b.projector != nil {
		n += b.projector.size
	}
	return n
}

// kind says what a .gguf file is for.
type kind int

const (
	kindModel kind = iota
	kindProjector
	// kindOther is something that only helps another model.
	kindOther
)

// helperNames are how the files start that only help another model. The metadata of a file
// decides too, so a name that is missing here costs nothing but a model that does not load.
var helperNames = []string{"mtp-", "imatrix", "dflash-", "eagle3-", "dspark-"}

func kindOfName(path string) kind {
	name := strings.ToLower(stem(path))
	switch {
	case strings.Contains(name, "mmproj"):
		return kindProjector
	case slices.ContainsFunc(helperNames, func(start string) bool { return strings.HasPrefix(name, start) }):
		return kindOther
	}
	return kindModel
}

func kindOf(data metadata) kind {
	switch {
	case data.projector():
		return kindProjector
	case data.kind != "" && data.kind != "model":
		return kindOther
	}
	return kindModel
}

// bundles groups files to models, sorted by path.
func bundles(files []file, kindOf func(file) kind) []bundle {
	files = slices.Clone(files)
	slices.SortFunc(files, func(a, b file) int { return cmp.Compare(a.path, b.path) })
	var out []bundle
	var projectors []file
	index := map[string]int{}
	for _, f := range files {
		switch kindOf(f) {
		case kindProjector:
			projectors = append(projectors, f)
			continue
		case kindOther:
			continue
		}
		name, part := splitPart(stem(f.path))
		key := f.path
		if part > 0 {
			key = folderOf(f.path) + "/" + name
		}
		if i, ok := index[key]; ok {
			out[i].files = append(out[i].files, f)
			continue
		}
		index[key] = len(out)
		out = append(out, bundle{name: safeName(name), files: []file{f}})
	}
	for i := range out {
		out[i].projector = projectorFor(out[i], out, projectors)
	}
	return out
}

// projectorFor returns the file in the folder of b, or else the nearest one above it, that
// lets b see pictures. A file that names no model belongs to b only if it can't belong to
// another model.
func projectorFor(b bundle, all []bundle, projectors []file) *file {
	model := family(b.name)
	for dir := folderOf(b.files[0].path); ; dir = path.Dir(dir) {
		alone := !slices.ContainsFunc(all, func(o bundle) bool {
			return family(o.name) != model && strings.HasPrefix(folderOf(o.files[0].path)+"/", strings.TrimSuffix(dir, "/")+"/")
		})
		var best *file
		for i, p := range projectors {
			if folderOf(p.path) != dir {
				continue
			}
			of := family(strings.ReplaceAll(strings.ToLower(stem(p.path)), "mmproj", ""))
			if of == "" && !alone || of != "" && !strings.HasPrefix(model, of) && !strings.HasPrefix(of, model) {
				continue
			}
			if best == nil || halfPrecision.MatchString(p.path) && !halfPrecision.MatchString(best.path) {
				best = &projectors[i]
			}
		}
		if best != nil || dir == path.Dir(dir) {
			return best
		}
	}
}

var (
	partName = regexp.MustCompile(`^(.+)-(\d{5})-of-\d{5}$`)
	// precision is the end of a name that says how the numbers of a model are stored.
	precision     = regexp.MustCompile(`(?i)(^|[-_.])(ud-)?(i?q|tq|b?f|mxfp)\d+(_[a-z0-9]+)*$`)
	halfPrecision = regexp.MustCompile(`(?i)(^|[^b])f16`)
	noLetters     = regexp.MustCompile(`[^\p{L}\p{N}]+`)
)

// family returns what the names of the same model in several precisions have in common.
func family(name string) string {
	return noLetters.ReplaceAllString(strings.ToLower(precision.ReplaceAllString(strings.Trim(name, "-_."), "")), "")
}

// splitPart returns the name of a model without the number of its part, and that number, or
// 0 for a model in one file.
func splitPart(stem string) (name string, part int) {
	m := partName.FindStringSubmatch(stem)
	if m == nil {
		return stem, 0
	}
	_, _ = fmt.Sscanf(m[2], "%d", &part)
	return m[1], part
}

func folderOf(p string) string { return path.Dir(filepath.ToSlash(p)) }

func stem(p string) string {
	base := path.Base(filepath.ToSlash(p))
	return strings.TrimSuffix(base, path.Ext(base))
}

// safeName makes a name that can be the title of a section in the settings of the server.
func safeName(name string) string {
	name = strings.Map(func(r rune) rune {
		switch {
		case r == '[':
			return '('
		case r == ']':
			return ')'
		case r < ' ', r == '*':
			return '_'
		}
		return r
	}, strings.TrimSpace(name))
	return cmp.Or(name, "model")
}
