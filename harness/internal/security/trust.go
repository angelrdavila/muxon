package security

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
	"github.com/angelrdavila/muxon/harness/internal/reach"
)

// TrustStore lists trusted workspace roots.
type TrustStore struct {
	Roots        []string          `json:"roots"`
	ConfigHashes map[string]string `json:"config_hashes,omitempty"`
}

// LoadTrust reads ~/.muxon/trust.json.
func LoadTrust() (TrustStore, error) {
	home, err := config.MuxonHome()
	if err != nil {
		return TrustStore{}, err
	}
	path := filepath.Join(home, "trust.json")
	var b []byte
	err = patiently(func() (err error) {
		b, err = os.ReadFile(path)
		return err
	})
	if err != nil {
		if os.IsNotExist(err) {
			return TrustStore{}, nil
		}
		return TrustStore{}, err
	}
	var s TrustStore
	if err := json.Unmarshal(b, &s); err != nil {
		return TrustStore{}, err
	}
	return s, nil
}

// trustWait is how long [UpdateTrust] waits for another program or session.
const trustWait = 10 * time.Second

// UpdateTrust changes the trust store. What other programs and sessions save at the same
// time is kept, and readers never see half a file.
func UpdateTrust(change func(*TrustStore)) error {
	home, err := config.MuxonHome()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(home, 0o755); err != nil {
		return err
	}
	lock, err := os.OpenFile(filepath.Join(home, "trust.lock"), os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }()
	ctx, cancel := context.WithTimeout(context.Background(), trustWait)
	defer cancel()
	if err := filelock.Lock(ctx, lock); err != nil {
		return err
	}
	s, err := LoadTrust()
	if err != nil {
		return err
	}
	change(&s)
	b, err := json.Marshal(s)
	if err != nil {
		return err
	}
	written := filepath.Join(home, "trust.json.new")
	if err := os.WriteFile(written, b, 0o644); err != nil {
		return err
	}
	return patiently(func() error { return os.Rename(written, filepath.Join(home, "trust.json")) })
}

// patiently tries again for a moment while do fails. Windows refuses to replace a file while
// another program or session reads it, and to read one that is being replaced.
func patiently(do func() error) error {
	const wait, pause = time.Second, 5 * time.Millisecond
	began := time.Now()
	for {
		err := do()
		if err == nil || errors.Is(err, fs.ErrNotExist) || time.Since(began) > wait {
			return err
		}
		time.Sleep(pause)
	}
}

// AddRoot adds a workspace root if missing.
func (s *TrustStore) AddRoot(root string) {
	root = filepath.Clean(root)
	for _, r := range s.Roots {
		if filepath.Clean(r) == root {
			return
		}
	}
	s.Roots = append(s.Roots, root)
}

// AddRootWithConfigHash records trust and optional muxon.toml hash.
func (s *TrustStore) AddRootWithConfigHash(root, hash string) {
	s.AddRoot(root)
	if hash == "" {
		return
	}
	if s.ConfigHashes == nil {
		s.ConfigHashes = map[string]string{}
	}
	s.ConfigHashes[filepath.Clean(root)] = hash
}

// HashMuxonToml returns sha256 of project muxon.toml when present.
func HashMuxonToml(workspaceRoot string) string {
	path := filepath.Join(workspaceRoot, "muxon.toml")
	b, err := os.ReadFile(path)
	if err != nil {
		return ""
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// RemoveRoot removes a workspace root, by whatever name it was added.
func (s *TrustStore) RemoveRoot(root string) {
	root = resolve(root)
	var out []string
	for _, r := range s.Roots {
		if resolve(r) != root {
			out = append(out, r)
		}
	}
	s.Roots = out
}

// resolve returns the path without links, or only cleaned if the folder can't be read.
func resolve(folder string) string {
	if resolved, err := filepath.EvalSymlinks(folder); err == nil {
		return resolved
	}
	return filepath.Clean(folder)
}

func within(folder, root string) bool {
	return folder == root || strings.HasPrefix(folder, root+string(os.PathSeparator))
}

// IsTrustedRoot reports whether the workspace is trusted for verify. Trust in a folder holds
// by whatever name it is reached, such as through a link.
func IsTrustedRoot(workspaceRoot string) bool {
	if os.Getenv("MUXON_TRUST") == "1" {
		return true
	}
	s, err := LoadTrust()
	if err != nil {
		return false
	}
	ws := filepath.Clean(workspaceRoot)
	if slices.ContainsFunc(s.Roots, func(r string) bool { return within(ws, filepath.Clean(r)) }) {
		return true
	}
	resolved := resolve(workspaceRoot)
	return anyResolved(s.Roots, resolve, func(r string) bool { return within(resolved, r) })
}

// anyResolved reports whether match is true for one of the folders without links. It resolves all
// at once and gives up on those that do not answer in time, so that a folder on a drive that is
// gone does not keep the user from working in the others.
func anyResolved(folders []string, resolve func(string) string, match func(string) bool) bool {
	answers := make(chan string, len(folders))
	for _, folder := range folders {
		go func() { answers <- resolve(folder) }()
	}
	late := time.After(reach.Patience)
	for range folders {
		select {
		case folder := <-answers:
			if match(folder) {
				return true
			}
		case <-late:
			return false
		}
	}
	return false
}

// WorkspaceTrusted combines CLI flag and trust store.
func WorkspaceTrusted(workspaceRoot string, flagTrust bool) bool {
	return flagTrust || IsTrustedRoot(workspaceRoot)
}
