package tools

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ResolveWorkspacePath resolves a relative path through ws and rejects lexical
// and symlink escapes from the workspace.
func ResolveWorkspacePath(ws WorkspaceOps, name string) (string, error) {
	if ws == nil {
		return "", fmt.Errorf("workspace is unavailable")
	}
	if err := validateRelativePath(name); err != nil {
		return "", err
	}
	abs, err := ws.Resolve(name)
	if err != nil {
		return "", err
	}
	return resolveContainedPath(ws.Root(), abs, name)
}

// ResolvePath resolves a relative path beneath root and rejects lexical and
// symlink escapes.
func ResolvePath(root, name string) (string, error) {
	if err := validateRelativePath(name); err != nil {
		return "", err
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	abs := filepath.Join(rootAbs, filepath.Clean(name))
	return resolveContainedPath(rootAbs, abs, name)
}

func validateRelativePath(name string) error {
	if name == "" {
		return fmt.Errorf("empty path")
	}
	if filepath.IsAbs(name) || filepath.VolumeName(name) != "" || os.IsPathSeparator(name[0]) {
		return fmt.Errorf("absolute path is not allowed: %s", name)
	}
	clean := filepath.Clean(name)
	if clean == ".." || strings.HasPrefix(clean, ".."+string(os.PathSeparator)) {
		return fmt.Errorf("path escapes workspace: %s", name)
	}
	return nil
}

func resolveContainedPath(root, abs, name string) (string, error) {
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	candidateAbs, err := filepath.Abs(abs)
	if err != nil {
		return "", err
	}
	if !pathWithin(rootAbs, candidateAbs) {
		return "", fmt.Errorf("path escapes workspace: %s", name)
	}
	resolvedRoot, err := filepath.EvalSymlinks(rootAbs)
	if err != nil {
		return "", err
	}
	resolvedCandidate, err := evalSymlinksAllowMissing(candidateAbs)
	if err != nil {
		return "", err
	}
	if !pathWithin(resolvedRoot, resolvedCandidate) {
		return "", fmt.Errorf("path escapes workspace through symlink: %s", name)
	}
	return candidateAbs, nil
}

func evalSymlinksAllowMissing(name string) (string, error) {
	resolved, err := filepath.EvalSymlinks(name)
	if err == nil || !os.IsNotExist(err) {
		return resolved, err
	}
	parent := filepath.Dir(name)
	if parent == name {
		return "", err
	}
	resolvedParent, parentErr := evalSymlinksAllowMissing(parent)
	if parentErr != nil {
		return "", parentErr
	}
	return filepath.Join(resolvedParent, filepath.Base(name)), nil
}

func pathWithin(root, name string) bool {
	rel, err := filepath.Rel(root, name)
	if err != nil || filepath.IsAbs(rel) {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator))
}

func canonicalRelativePath(root, name string) (string, error) {
	resolvedRoot, err := filepath.EvalSymlinks(root)
	if err != nil {
		return "", err
	}
	resolvedName, err := evalSymlinksAllowMissing(name)
	if err != nil {
		return "", err
	}
	rel, err := filepath.Rel(resolvedRoot, resolvedName)
	if err != nil {
		return "", err
	}
	return normalizePolicyPath(rel), nil
}
