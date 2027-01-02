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
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/filelock"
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

// RemoveRoot removes a workspace root, also when it was added by another path that leads to
// the same folder.
func (s *TrustStore) RemoveRoot(root string) {
	root = filepath.Clean(root)
	resolved := resolvePath(root)
	var out []string
	for _, r := range s.Roots {
		if filepath.Clean(r) != root && resolvePath(r) != resolved {
			out = append(out, r)
		}
	}
	s.Roots = out
}

// resolvePath returns the path without links and, on Windows, without short names. One that
// does not exist stays as it is.
func resolvePath(path string) string {
	if resolved, err := filepath.EvalSymlinks(path); err == nil {
		return resolved
	}
	return filepath.Clean(path)
}

// isWithin reports whether path is root or below it.
func isWithin(path, root string) bool {
	return path == root || strings.HasPrefix(path, strings.TrimSuffix(root, string(os.PathSeparator))+string(os.PathSeparator))
}

// IsTrustedRoot reports whether the workspace is trusted for verify. It does not matter which
// of the paths that lead to a folder the user trusted.
func IsTrustedRoot(workspaceRoot string) bool {
	if os.Getenv("MUXON_TRUST") == "1" {
		return true
	}
	s, err := LoadTrust()
	if err != nil {
		return false
	}
	ws, resolved := filepath.Clean(workspaceRoot), resolvePath(workspaceRoot)
	for _, r := range s.Roots {
		if isWithin(ws, filepath.Clean(r)) || isWithin(resolved, resolvePath(r)) {
			return true
		}
	}
	return false
}

// WorkspaceTrusted combines CLI flag and trust store.
func WorkspaceTrusted(workspaceRoot string, flagTrust bool) bool {
	return flagTrust || IsTrustedRoot(workspaceRoot)
}
