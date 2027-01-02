// Package llamacpp runs the models in GGUF files with llama.cpp. It installs llama-server,
// finds and downloads models, and runs the server while muxon needs it.
//
// The files of the user stay where they are. What muxon downloads goes to the folder
// llamacpp in the home folder of muxon.
package llamacpp

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/config"
)

// Engine runs the models of one provider. It is safe for concurrent use.
type Engine struct {
	provider string
	web      web
	// releases is the address of the releases of llama.cpp.
	releases string

	// turn holds one token, for whoever starts, changes or stops the server.
	turn    chan struct{}
	running *server
}

// installing lets one engine at a time install the program that all of them share.
var installing sync.Mutex

func newEngine(provider string) *Engine {
	return &Engine{provider: provider, web: newWeb(), releases: releasesURL, turn: make(chan struct{}, 1)}
}

var engines = struct {
	sync.Mutex
	byProvider map[string]*Engine
}{byProvider: map[string]*Engine{}}

// For returns the engine of a provider. Every caller in this process gets the same one, so
// that a model is in memory only once.
func For(provider string) *Engine {
	engines.Lock()
	defer engines.Unlock()
	e := engines.byProvider[provider]
	if e == nil {
		e = newEngine(provider)
		engines.byProvider[provider] = e
	}
	return e
}

// StopAll stops every server that muxon started. A later request starts it again.
func StopAll() {
	engines.Lock()
	all := make([]*Engine, 0, len(engines.byProvider))
	for _, e := range engines.byProvider {
		all = append(all, e)
	}
	engines.Unlock()
	var stopping sync.WaitGroup
	for _, e := range all {
		stopping.Go(e.Stop)
	}
	stopping.Wait()
}

// folder returns a folder that muxon keeps for llama.cpp. It may not exist yet.
func folder(name string) (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(home, "llamacpp", name))
}

// Progress says how far a download is. Total is 0 when nobody knows it.
type Progress struct {
	Name        string
	Done, Total int64
}

// Added is what [Engine.Add] added: models, or the address of a server.
type Added struct {
	Models  []string
	Address string
}

// Add makes the models at source known to muxon, and downloads what is not on this computer
// yet. A source is a model file, a folder with models, a link to a model file or to the page
// of a model, or the address of a server that already runs. It returns a [*ChoiceError] when
// the user has to pick one of several models. report may be nil.
func (e *Engine) Add(ctx context.Context, source string, report func(Progress)) (Added, error) {
	if report == nil {
		report = func(Progress) {}
	}
	found, err := e.web.resolve(ctx, source)
	if err != nil {
		return Added{}, err
	}
	if found.address != "" {
		err := config.ChangeProvider(e.provider, func(own *config.ProviderDef) { own.BaseURL = found.address })
		return Added{Address: found.address}, err
	}
	if found.path != "" {
		if err := checkFiles(found.path); err != nil {
			return Added{}, err
		}
	}
	if err := e.install(ctx, true, report); err != nil {
		return Added{}, err
	}
	added := found.path
	if found.download != nil {
		if added, err = e.web.download(ctx, *found.download, "models", report); err != nil {
			return Added{}, err
		}
	}
	err = config.ChangeProvider(e.provider, func(own *config.ProviderDef) {
		own.BaseURL = ""
		if found.path != "" && !slices.Contains(own.ModelPaths, found.path) {
			own.ModelPaths = append(own.ModelPaths, found.path)
		}
	})
	if err != nil {
		return Added{}, err
	}
	inventory, err := e.Inventory()
	if err != nil {
		return Added{}, err
	}
	out := Added{Models: inventory.within(added)}
	if len(out.Models) == 0 {
		return Added{}, fmt.Errorf("%s has no model that llama.cpp can run", added)
	}
	return out, nil
}

// checkFiles returns an error if path has no model that llama.cpp can run.
func checkFiles(path string) error {
	entry, models := scanPath(path)
	if len(models) > 0 {
		return nil
	}
	return entry.Err
}

// Removed is what [Engine.Remove] did. Freed is the size of the files that it deleted.
type Removed struct {
	Name    string
	Deleted bool
	Freed   int64
}

// Remove forgets a file or folder of the user, whose files stay, or deletes a model that
// muxon downloaded. name is the [Entry.Name], or the name of a model.
func (e *Engine) Remove(name string) (Removed, error) {
	inventory, err := e.Inventory()
	if err != nil {
		return Removed{}, err
	}
	entry, err := inventory.entry(name)
	if err != nil {
		return Removed{}, err
	}
	if !entry.Downloaded {
		err := config.ChangeProvider(e.provider, func(own *config.ProviderDef) {
			if entry.Address {
				own.BaseURL = ""
				return
			}
			own.ModelPaths = slices.DeleteFunc(own.ModelPaths, func(p string) bool { return p == entry.Name })
		})
		return Removed{Name: entry.Name}, err
	}
	err = deleteFiles(entry.files)
	if err != nil {
		// Windows deletes no file that a server has open.
		e.Stop()
		err = deleteFiles(entry.files)
	}
	return Removed{Name: entry.Name, Deleted: true, Freed: entry.Size}, err
}

// deleteFiles deletes files that muxon downloaded, and the folders that are empty then.
func deleteFiles(files []string) error {
	root, err := folder("models")
	if err != nil {
		return err
	}
	for _, file := range files {
		if err := os.Remove(file); err != nil && !os.IsNotExist(err) {
			return err
		}
	}
	for _, file := range files {
		for dir := filepath.Dir(file); inside(root, dir) && dir != root; dir = filepath.Dir(dir) {
			if os.Remove(dir) != nil {
				break
			}
		}
	}
	return nil
}

func inside(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && filepath.IsLocal(rel)
}
