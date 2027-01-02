// Package claims lets every muxon program of a user know which sessions are open and in
// which folders a goal changes files. A claim is a file in muxon's home folder that its
// program keeps locked, so a program that dies leaves no claim behind.
package claims

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
	"github.com/angelrdavila/muxon/harness/internal/incognito"
	"github.com/angelrdavila/muxon/harness/internal/security"
)

const (
	// turnWait is how long a claim waits for the other programs that look at the claims.
	turnWait = time.Second
	// maxClaim is the size of the largest claim that is read.
	maxClaim  = 64 << 10
	turnName  = "turn"
	extension = ".claim"
)

// Claim says what a session does.
type Claim struct {
	// Folder is the workspace of the session.
	Folder  string `json:"folder"`
	Session string `json:"session"`
	// Title names the session for the user. It may be empty, as it is for an incognito chat.
	Title string `json:"title,omitempty"`
	// Works is set while the session changes files. Otherwise it is only open.
	Works bool `json:"works,omitempty"`
}

// BusyError means that another session changes files in the folder.
type BusyError struct {
	// By is the claim of the other session.
	By Claim
	// Elsewhere is set when another muxon program made it.
	Elsewhere bool
}

func (e *BusyError) Error() string {
	name := "another session"
	if e.By.Title != "" {
		name = "the session “" + e.By.Title + "”"
	}
	if e.Elsewhere {
		name += " in another muxon window or terminal"
	}
	return name + " is working in " + e.By.Folder
}

// ErrOpen is returned when another muxon program has the session open.
var ErrOpen = errors.New("this session is already open in another muxon window or terminal")

// ErrInUse is returned for a folder in which a session is open.
var ErrInUse = errors.New("a session is open there. Close it first")

// Held is a claim that holds until [Held.Release] or the end of the program.
type Held struct {
	claim Claim
	name  string
	// file is locked. It is nil when the claim could not be written.
	file *os.File
	once sync.Once
}

// here are the claims of this program. They also count when files can't be locked.
var here = struct {
	sync.Mutex
	held map[*Held]struct{}
}{held: map[*Held]struct{}{}}

// Open claims a session, so that nobody else opens it. It returns [ErrOpen] if someone has.
func Open(folder, session string) (*Held, error) {
	same := newComparison(folder, sameFolder)
	return take(Claim{Folder: folder, Session: session}, same, func(other Claim, _ bool) error {
		if other.Works || other.Session != session {
			return nil
		}
		open, err := same.with(other.Folder)
		if open {
			return ErrOpen
		}
		return err
	})
}

// Work claims a folder for a session that is about to change files there. It returns a
// [BusyError] if another session does so in a folder that [Overlap]s with it. With share, the
// claim is made all the same and returned with the error.
func Work(claim Claim, share bool) (*Held, error) {
	claim.Works = true
	claim.Title = security.RedactSecrets(claim.Title)
	if incognito.Of(resolve(claim.Folder)) != "" {
		claim.Title = ""
	}
	var busy error
	overlap := newComparison(claim.Folder, Overlap)
	held, err := take(claim, overlap, func(other Claim, elsewhere bool) error {
		if !other.Works {
			return nil
		}
		if overlaps, err := overlap.with(other.Folder); err != nil || !overlaps {
			return err
		}
		busy = &BusyError{By: other, Elsewhere: elsewhere}
		if share {
			return nil
		}
		return busy
	})
	if err != nil {
		return nil, err
	}
	return held, busy
}

// Clear claims a folder that is about to be deleted. It returns a [BusyError] if a session
// changes files there, and [ErrInUse] if one is only open.
func Clear(folder string) (*Held, error) {
	overlap := newComparison(folder, Overlap)
	return take(Claim{Folder: folder, Works: true}, overlap, func(other Claim, elsewhere bool) error {
		overlaps, err := overlap.with(other.Folder)
		switch {
		case err != nil || !overlaps:
			return err
		case other.Works:
			return &BusyError{By: other, Elsewhere: elsewhere}
		default:
			return ErrInUse
		}
	})
}

// take makes a claim unless refuse returns an error for one that exists. When the claims of
// other programs can't be used, it says so in the log and only looks at those of this one. refuse
// asks folders how it relates to the other, and is called again once that is known.
func take(claim Claim, folders *comparison, refuse func(other Claim, elsewhere bool) error) (*Held, error) {
	for {
		held, err := tryTake(claim, refuse)
		if !folders.learn(err) {
			return held, err
		}
	}
}

func tryTake(claim Claim, refuse func(other Claim, elsewhere bool) error) (*Held, error) {
	here.Lock()
	defer here.Unlock()
	names := map[string]bool{}
	for held := range here.held {
		names[held.name] = true
		if err := refuse(held.claim, false); err != nil {
			return nil, err
		}
	}
	held := &Held{claim: claim}
	refused, err := held.write(names, refuse)
	if refused != nil {
		return nil, refused
	}
	if err != nil {
		slog.Warn("other muxon programs can't see what this one works on", "err", err)
	}
	here.held[held] = struct{}{}
	return held, nil
}

// write looks at the claims of other programs, which are those that names does not have, and
// adds this one. refused is what refuse returned.
func (h *Held) write(names map[string]bool, refuse func(Claim, bool) error) (refused, err error) {
	home, err := config.MuxonHome()
	if err != nil {
		return nil, err
	}
	folder := filepath.Join(home, "claims")
	if err := os.MkdirAll(folder, 0o700); err != nil {
		return nil, err
	}
	turn, err := os.OpenFile(filepath.Join(folder, turnName), os.O_CREATE|os.O_RDWR, 0o600) //nolint:gosec // G304: the path is always in muxon's home folder
	if err != nil {
		return nil, err
	}
	defer func() { _ = turn.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), turnWait)
	defer cancel()
	if err := filelock.Lock(ctx, turn); err != nil {
		return nil, err
	}
	others, err := read(folder, names)
	if err != nil {
		return nil, err
	}
	for _, other := range others {
		if refused := refuse(other, true); refused != nil {
			return refused, nil
		}
	}
	return nil, h.create(folder)
}

func (h *Held) create(folder string) error {
	content, err := json.Marshal(h.claim)
	if err != nil {
		return err
	}
	file, err := os.CreateTemp(folder, "*"+extension)
	if err != nil {
		return err
	}
	_, err = file.Write(content)
	if err == nil {
		err = filelock.Try(file)
	}
	if err != nil {
		return errors.Join(err, file.Close(), os.Remove(file.Name()))
	}
	h.file, h.name = file, file.Name()
	return nil
}

// read returns the claims in folder that names does not have, and removes those whose program
// is gone. The caller has the turn.
func read(folder string, names map[string]bool) ([]Claim, error) {
	entries, err := os.ReadDir(folder)
	if err != nil {
		return nil, err
	}
	var claims []Claim
	for _, entry := range entries {
		name := filepath.Join(folder, entry.Name())
		if !strings.HasSuffix(name, extension) || names[name] {
			continue
		}
		claim, held, err := readOne(name)
		switch {
		case err != nil:
			slog.Warn("a claim of another muxon program can't be read", "err", err)
		case held:
			claims = append(claims, claim)
		default:
			if err := os.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
				slog.Warn("an old claim can't be removed", "err", err)
			}
		}
	}
	return claims, nil
}

// readOne returns the claim in a file, and whether its program still holds it.
func readOne(name string) (claim Claim, held bool, err error) {
	file, err := os.OpenFile(name, os.O_RDWR, 0) //nolint:gosec // G304: the path is always in muxon's home folder
	if errors.Is(err, fs.ErrNotExist) {
		return Claim{}, false, nil
	}
	if err != nil {
		return Claim{}, false, err
	}
	defer func() { _ = file.Close() }()
	if err := filelock.Try(file); !errors.Is(err, filelock.ErrHeld) {
		return Claim{}, false, err
	}
	content, err := io.ReadAll(io.LimitReader(file, maxClaim))
	if err == nil {
		err = json.Unmarshal(content, &claim)
	}
	if err != nil {
		return Claim{}, true, fmt.Errorf("%s: %w", name, err)
	}
	return claim, true, nil
}

// Release ends the claim. It may be called more than once, and on nil.
func (h *Held) Release() {
	if h == nil {
		return
	}
	h.once.Do(func() {
		here.Lock()
		defer here.Unlock()
		delete(here.held, h)
		if h.file == nil {
			return
		}
		err := h.file.Close()
		if gone := os.Remove(h.name); !errors.Is(gone, fs.ErrNotExist) {
			err = errors.Join(err, gone)
		}
		if err != nil {
			slog.Warn("an old claim can't be removed", "err", err)
		}
	})
}
