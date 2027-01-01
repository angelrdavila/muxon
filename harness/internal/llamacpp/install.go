package llamacpp

import (
	"archive/tar"
	"archive/zip"
	"bytes"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
)

const (
	// serverName is the program that muxon runs.
	serverName = "llama-server"
	// updateAfter is how old muxon's own llama.cpp may be when the user adds a model, which
	// may need a newer one.
	updateAfter = 24 * time.Hour
	// checkLimit bounds the first start of the program, which a virus scanner may slow down.
	checkLimit = 2 * time.Minute
	// neededFlag is a flag of every version that can run several models.
	neededFlag = "--models-preset"
	// currentFile names the program that muxon installed last, and the one before.
	currentFile = "current"
)

const ownHint = `Install it yourself so that ` + serverName + ` is in PATH, or name it in ~/.muxon/config.toml: [llamacpp] path = "/path/to/` + serverName + `"`

func (e *Engine) install(ctx context.Context, update bool, report func(Progress)) error {
	_, err := e.program(ctx, update, report)
	return err
}

// program returns the llama-server to run: the one that the user names in config.toml, else
// the one in PATH, else muxon's own, which it downloads if needed. update asks for a new one
// if muxon's own is old.
func (e *Engine) program(ctx context.Context, update bool, report func(Progress)) (string, error) {
	e.installing.Lock()
	defer e.installing.Unlock()
	user, err := config.LoadUserConfig()
	if err != nil {
		return "", fmt.Errorf("read config.toml: %w", err)
	}
	if name := user.LlamaCpp.Path; name != "" {
		program, err := exec.LookPath(name)
		if err == nil {
			err = checkProgram(ctx, program)
		}
		if err != nil {
			return "", fmt.Errorf("the program that [llamacpp] path in ~/.muxon/config.toml names can't be used: %w", err)
		}
		return program, nil
	}
	if program, err := exec.LookPath(serverName); err == nil {
		if err = checkProgram(ctx, program); err == nil {
			return program, nil
		}
		slog.Warn("muxon uses its own llama.cpp, not the one in PATH", "path", program, "err", err)
	}
	bin, err := folder("bin")
	if err != nil {
		return "", err
	}
	own, since := installed(bin)
	if own != "" && (!update || time.Since(since) < updateAfter) {
		return own, nil
	}
	fresh, err := e.installLatest(ctx, bin, own, report)
	if err == nil {
		return fresh, nil
	}
	if own != "" && ctx.Err() == nil {
		slog.Warn("llama.cpp was not updated", "err", err)
		return own, nil
	}
	if ctx.Err() == nil {
		err = fmt.Errorf("install llama.cpp: %w. %s", err, ownHint)
	}
	return "", err
}

// installed returns the program that muxon installed, and when it last looked for a newer
// one.
func installed(bin string) (program string, since time.Time) {
	names := readCurrent(bin)
	if len(names) == 0 {
		return "", time.Time{}
	}
	program = filepath.Join(bin, names[0])
	info, err := os.Stat(filepath.Join(bin, currentFile))
	if err != nil {
		return "", time.Time{}
	}
	if _, err := os.Stat(program); err != nil {
		return "", time.Time{}
	}
	return program, info.ModTime()
}

func readCurrent(bin string) []string {
	data, err := os.ReadFile(filepath.Join(bin, currentFile))
	if err != nil {
		return nil
	}
	return slices.DeleteFunc(strings.Split(strings.TrimSpace(string(data)), "\n"), func(name string) bool {
		return !filepath.IsLocal(name)
	})
}

// installLatest downloads the newest llama.cpp, unless own is that one, and returns the
// program. It keeps own, because another muxon may still run it.
func (e *Engine) installLatest(ctx context.Context, bin, own string, report func(Progress)) (string, error) {
	latest, archives, err := e.latest(ctx, runtime.GOOS, runtime.GOARCH)
	if err != nil {
		return "", err
	}
	tag := localFolder([]string{latest.Tag})
	if tag == "" {
		return "", errors.New("the release has no name")
	}
	oldName := ""
	if own != "" {
		if oldName, err = filepath.Rel(bin, own); err != nil {
			return "", err
		}
		if strings.HasPrefix(oldName, tag+"-") {
			now := time.Now()
			return own, os.Chtimes(filepath.Join(bin, currentFile), now, now)
		}
	}
	var problems []error
	for _, archive := range archives {
		program, err := e.installArchive(ctx, bin, tag, archive, report)
		if err != nil {
			if ctx.Err() != nil {
				return "", err
			}
			problems = append(problems, fmt.Errorf("%s: %w", archive.Name, err))
			continue
		}
		name, err := filepath.Rel(bin, program)
		if err != nil {
			return "", err
		}
		if err := os.WriteFile(filepath.Join(bin, currentFile), []byte(name+"\n"+oldName+"\n"), 0o644); err != nil {
			return "", err
		}
		removeOthers(bin, name, oldName)
		return program, nil
	}
	return "", errors.Join(problems...)
}

// installArchive unpacks an archive into a folder of its own and returns the program in it.
func (e *Engine) installArchive(ctx context.Context, bin, tag string, archive asset, report func(Progress)) (program string, err error) {
	get := archive.request(filepath.ToSlash(bin))
	_, err = e.web.fetch(ctx, get, func(done, total int64) {
		report(Progress{Name: "llama.cpp " + tag, Done: done, Total: total})
	})
	if err != nil {
		return "", err
	}
	defer os.Remove(get.dest)
	into, err := os.MkdirTemp(bin, tag+"-")
	if err != nil {
		return "", err
	}
	defer func() {
		if err != nil {
			_ = os.RemoveAll(into)
		}
	}()
	if err := unpack(get.dest, into); err != nil {
		return "", fmt.Errorf("unpack: %w", err)
	}
	if program, err = findProgram(into); err != nil {
		return "", err
	}
	return program, checkProgram(ctx, program)
}

func removeOthers(bin string, keep ...string) {
	entries, err := os.ReadDir(bin)
	if err != nil {
		return
	}
	for _, entry := range entries {
		kept := slices.ContainsFunc(keep, func(name string) bool {
			return strings.HasPrefix(filepath.ToSlash(name), entry.Name()+"/")
		})
		if !entry.IsDir() || kept {
			continue
		}
		if err := os.RemoveAll(filepath.Join(bin, entry.Name())); err != nil {
			slog.Warn("an old llama.cpp was not removed", "err", err)
		}
	}
}

func findProgram(dir string) (string, error) {
	want := serverName
	if runtime.GOOS == "windows" {
		want += ".exe"
	}
	var found string
	err := filepath.WalkDir(dir, func(path string, entry fs.DirEntry, err error) error {
		if err == nil && !entry.IsDir() && entry.Name() == want {
			found = path
			return fs.SkipAll
		}
		return err
	})
	if err == nil && found == "" {
		err = fmt.Errorf("the archive has no %s", want)
	}
	return found, err
}

type checkedProgram struct {
	path     string
	modified time.Time
}

// checked has the programs that passed [checkProgram].
var checked sync.Map

// checkProgram returns an error unless program starts and can run several models.
func checkProgram(ctx context.Context, program string) error {
	info, err := os.Stat(program)
	if err != nil {
		return err
	}
	key := checkedProgram{program, info.ModTime()}
	if _, ok := checked.Load(key); ok {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, checkLimit)
	defer cancel()
	var out bytes.Buffer
	code, err := subproc.RunTo(ctx, []string{program, "--help"}, subproc.Options{Output: &out})
	switch {
	case err != nil:
		return fmt.Errorf("start %s: %w", program, err)
	case strings.Contains(out.String(), neededFlag):
		checked.Store(key, true)
		return nil
	case code != 0:
		return fmt.Errorf("%s does not start (exit code %d): %s", program, code, lastLines(out.String(), 3))
	}
	return fmt.Errorf("%s is too old, because it has no flag %s; update it", program, neededFlag)
}

func lastLines(text string, n int) string {
	lines := strings.Split(strings.TrimSpace(subproc.PlainText(text)), "\n")
	return strings.TrimSpace(strings.Join(lines[max(len(lines)-n, 0):], "\n"))
}

// unpack writes the files of an archive below into, and never anywhere else.
func unpack(archive, into string) error {
	root, err := os.OpenRoot(into)
	if err != nil {
		return err
	}
	defer root.Close()
	if strings.HasSuffix(archive, ".zip") {
		return unpackZip(archive, root)
	}
	return unpackTar(archive, root)
}

func unpackZip(archive string, root *os.Root) error {
	r, err := zip.OpenReader(archive)
	if err != nil {
		return err
	}
	defer r.Close()
	for _, f := range r.File {
		if f.FileInfo().IsDir() {
			continue
		}
		content, err := f.Open()
		if err != nil {
			return err
		}
		err = writeFile(root, f.Name, f.Mode(), content, int64(f.UncompressedSize64))
		if err := errors.Join(err, content.Close()); err != nil {
			return err
		}
	}
	return nil
}

func unpackTar(archive string, root *os.Root) error {
	file, err := os.Open(archive)
	if err != nil {
		return err
	}
	defer file.Close()
	plain, err := gzip.NewReader(file)
	if err != nil {
		return err
	}
	for r := tar.NewReader(plain); ; {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return err
		}
		switch h.Typeflag {
		case tar.TypeReg:
			err = writeFile(root, h.Name, h.FileInfo().Mode(), r, h.Size)
		case tar.TypeSymlink:
			err = writeLink(root, h.Name, h.Linkname)
		}
		if err != nil {
			return err
		}
	}
}

func writeFile(root *os.Root, name string, mode fs.FileMode, content io.Reader, size int64) error {
	name = filepath.FromSlash(name)
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	file, err := root.OpenFile(name, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, mode.Perm()|0o600)
	if err != nil {
		return err
	}
	_, err = io.CopyN(file, content, size)
	return errors.Join(err, file.Close())
}

// writeLink makes a link to another file of the archive, such as to a library whose name
// has the whole version.
func writeLink(root *os.Root, name, target string) error {
	if path.IsAbs(target) || !filepath.IsLocal(filepath.FromSlash(path.Join(path.Dir(name), target))) {
		return fmt.Errorf("%s links to %s, which is not in the archive", name, target)
	}
	name = filepath.FromSlash(name)
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	return root.Symlink(filepath.FromSlash(target), name)
}
