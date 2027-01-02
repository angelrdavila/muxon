// Package incognito gives a chat of which nothing is kept a place of its own. That is a folder
// outside of muxon's home folder, with the files of the chat and everything that muxon writes
// down about it, and it is deleted as a whole. [Home] leads what belongs to the chat there, so
// code that asks for the home folder of a workspace keeps nothing of such a chat by itself.
package incognito

import (
	"context"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"regexp"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
)

const (
	prefix = "muxon-incognito-"
	// filesName is the workspace of the chat, and homeName what [Home] returns for it.
	filesName = "files"
	homeName  = "muxon"
	ownerName = "owner.json"
	// recordsName is the folder in muxon's home folder that says which chats there are. It has
	// nothing of what they are about.
	recordsName = "incognito"

	lockWait = time.Second
	// unfinished is how long a record that can't be read may belong to a chat that is just
	// being made.
	unfinished = time.Minute
	maxRecord  = 64 << 10
)

// folderName matches the folders of chats, so that a project with a similar name is none.
var folderName = regexp.MustCompile(`^` + prefix + `\d{8}T\d{6}Z-[0-9a-f]{6}$`)

// How long a program that still uses a file in the folder may keep it from being deleted.
var (
	deleteWait  = 5 * time.Second
	deletePause = 50 * time.Millisecond
)

// ErrOver means that an incognito chat was closed, so muxon keeps nothing for it any more.
var ErrOver = errors.New("this incognito chat is closed")

// record says where a chat is. It is in muxon's home folder, and again in the folder itself,
// which proves that muxon made that folder.
type record struct {
	Folder string `json:"folder"`
	Token  string `json:"token"`
}

// Folder is the place of one chat. Its record stays locked for as long as the program runs, so
// that no other one takes it for what a crash has left.
type Folder struct {
	root   string
	info   fs.FileInfo
	record *os.File

	once sync.Once
	err  error
}

// New makes the place of a chat. id is the ID of its session.
func New(id string) (made *Folder, err error) {
	if !folderName.MatchString(prefix + id) {
		return nil, fmt.Errorf("%q can't be the id of an incognito chat", id)
	}
	temp, err := filepath.EvalSymlinks(os.TempDir())
	if err != nil {
		return nil, fmt.Errorf("find the folder for temporary files: %w", err)
	}
	if temp, err = filepath.Abs(temp); err != nil {
		return nil, err
	}
	f := &Folder{root: filepath.Join(temp, prefix+id)}
	if f.record, err = newRecord(id); err != nil {
		return nil, fmt.Errorf("remember the folder of the chat until it is deleted: %w", err)
	}
	change(1)
	defer func() {
		if err != nil {
			err = errors.Join(err, f.Delete())
		}
	}()
	content, err := json.Marshal(record{Folder: f.root, Token: rand.Text()})
	if err != nil {
		return nil, err
	}
	if _, err := f.record.Write(content); err != nil {
		return nil, err
	}
	if err := f.record.Sync(); err != nil {
		return nil, err
	}
	if err := os.Mkdir(f.root, 0o700); err != nil {
		return nil, err
	}
	if f.info, err = os.Lstat(f.root); err != nil {
		return nil, err
	}
	err = os.WriteFile(filepath.Join(f.root, ownerName), content, 0o600)
	return f, errors.Join(err, os.Mkdir(f.Files(), 0o700), os.Mkdir(filepath.Join(f.root, homeName), 0o700))
}

// newRecord makes the record of a chat and locks it.
func newRecord(id string) (*os.File, error) {
	folder, err := records()
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	file, err := os.OpenFile(filepath.Join(folder, id), os.O_CREATE|os.O_EXCL|os.O_RDWR, 0o600) //nolint:gosec // G304: the path is always in muxon's home folder
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithTimeout(context.Background(), lockWait)
	defer cancel()
	if err := filelock.Lock(ctx, file); err != nil {
		return nil, errors.Join(err, file.Close(), os.Remove(file.Name()))
	}
	return file, nil
}

func records() (string, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return "", err
	}
	return filepath.Abs(filepath.Join(home, recordsName))
}

// Files is the workspace of the chat.
func (f *Folder) Files() string { return filepath.Join(f.root, filesName) }

// Check makes sure that the workspace is still the folder that muxon made, and not a link.
func (f *Folder) Check() error {
	if err := f.same(); err != nil {
		return err
	}
	info, err := os.Lstat(f.Files())
	if err != nil {
		return fmt.Errorf("the folder of the chat can't be opened: %w", err)
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is a link or a file, not the folder that muxon made", f.Files())
	}
	return nil
}

func (f *Folder) same() error {
	info, err := os.Lstat(f.root)
	if err != nil {
		return fmt.Errorf("the folder of the chat can't be opened: %w", err)
	}
	if f.info == nil || !info.IsDir() || !os.SameFile(info, f.info) {
		return fmt.Errorf("%s is not the folder that muxon made", f.root)
	}
	return nil
}

// Delete deletes the folder with everything in it, and the record. It follows no links. What
// can't be deleted now has its turn in [Sweep]. Later calls return the same.
func (f *Folder) Delete() error {
	f.once.Do(func() {
		defer change(-1)
		if _, err := os.Lstat(f.root); !errors.Is(err, fs.ErrNotExist) && f.info != nil {
			if f.err = f.same(); f.err == nil {
				f.err = remove(f.root, deleteWait)
			}
		}
		name := f.record.Name()
		closed := f.record.Close()
		if f.err == nil {
			f.err = errors.Join(closed, gone(os.Remove(name)))
		}
	})
	return f.err
}

// remove deletes the folder of a chat. The proof that it is one goes last, so that what is left
// can still be deleted later. It tries again for as long as wait says.
func remove(root string, wait time.Duration) error {
	parent, err := os.OpenRoot(filepath.Dir(root))
	if err != nil {
		return err
	}
	defer func() { _ = parent.Close() }()
	name, until := filepath.Base(root), time.Now().Add(wait)
	for {
		err := errors.Join(parent.RemoveAll(filepath.Join(name, filesName)), parent.RemoveAll(filepath.Join(name, homeName)))
		if err == nil {
			err = parent.RemoveAll(name)
		}
		if err == nil || time.Now().After(until) {
			return err
		}
		time.Sleep(deletePause)
	}
}

func gone(err error) error {
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	return err
}

// Sweep deletes what is left of chats whose program ended without closing them. It leaves those
// of running programs alone, and every folder that muxon did not make.
func Sweep() error {
	folder, err := records()
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(folder)
	if err != nil {
		return gone(err)
	}
	var failed []error
	for _, entry := range entries {
		if err := sweep(filepath.Join(folder, entry.Name())); err != nil {
			failed = append(failed, fmt.Errorf("delete what an incognito chat has left: %w", err))
		}
	}
	return errors.Join(failed...)
}

func sweep(name string) error {
	file, err := os.OpenFile(name, os.O_RDWR, 0) //nolint:gosec // G304: the path is always in muxon's home folder
	if err != nil {
		return gone(err)
	}
	done, err := sweepHeld(file)
	err = errors.Join(err, file.Close())
	if done {
		err = errors.Join(err, gone(os.Remove(name)))
	}
	return err
}

// sweepHeld deletes the folder that a record names. done is false while the record has to stay.
func sweepHeld(file *os.File) (done bool, err error) {
	if err := filelock.Try(file); err != nil {
		if errors.Is(err, filelock.ErrHeld) {
			return false, nil
		}
		return false, err
	}
	content, err := io.ReadAll(io.LimitReader(file, maxRecord))
	if err != nil {
		return false, err
	}
	var r record
	if json.Unmarshal(content, &r) != nil {
		info, err := file.Stat()
		return err == nil && time.Since(info.ModTime()) > unfinished, err
	}
	if !filepath.IsAbs(r.Folder) || filepath.Base(r.Folder) != prefix+filepath.Base(file.Name()) || rootOf(r.Folder) != r.Folder {
		slog.Warn("a record of an incognito chat names a folder that muxon did not make, which stays", "folder", r.Folder)
		return true, nil
	}
	switch info, err := os.Lstat(r.Folder); {
	case errors.Is(err, fs.ErrNotExist):
		return true, nil
	case err != nil:
		return false, err
	case !info.IsDir() || !r.proven():
		if !info.IsDir() || os.Remove(r.Folder) != nil {
			slog.Warn("a folder is not the one that muxon made for an incognito chat, so it stays", "folder", r.Folder)
		}
		return true, nil
	}
	err = remove(r.Folder, 0)
	return err == nil, err
}

// proven reports whether the folder has the same record in it.
func (r record) proven() bool {
	content, err := os.ReadFile(filepath.Join(r.Folder, ownerName))
	var own record
	return err == nil && json.Unmarshal(content, &own) == nil && r.Token != "" && own == r
}

// Of returns the workspace of the incognito chat that path is in, or "" if it is in none. Path
// must have no links.
func Of(path string) string {
	root := rootOf(path)
	if root == "" {
		return ""
	}
	return filepath.Join(root, filesName)
}

// rootOf goes only by the name, which also holds after the chat is closed: what comes late must
// not end up with what muxon keeps.
func rootOf(path string) string {
	for at := filepath.Clean(path); ; at = filepath.Dir(at) {
		if folderName.MatchString(filepath.Base(at)) {
			return at
		}
		if at == filepath.Dir(at) {
			return ""
		}
	}
}

// Temp returns where temporary files about work in a folder go. It is empty for the usual place,
// and for an incognito chat a folder that is deleted with it.
func Temp(folder string) (string, error) {
	home, err := Home(folder)
	if err != nil || rootOf(home) == "" {
		return "", err
	}
	return home, nil
}

// Home returns the folder in which muxon keeps what it remembers about work in a folder. That is
// muxon's home folder, except for an incognito chat, which has one that is deleted with it. It
// returns [ErrOver] once it is.
func Home(folder string) (string, error) {
	if whole, err := filepath.Abs(folder); err == nil && folder != "" {
		folder = whole
	}
	root := rootOf(folder)
	if root == "" {
		return config.MuxonHome()
	}
	home := filepath.Join(root, homeName)
	if _, err := os.Stat(home); err != nil {
		return "", ErrOver
	}
	return home, nil
}
