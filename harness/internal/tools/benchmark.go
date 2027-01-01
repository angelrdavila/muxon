package tools

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/mockup"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

// BenchmarkPolicy enables immutable-base tool protections for one benchmark
// run. GraderPaths and ProtectedPaths name additional workspace-relative files
// or directories that candidates cannot create, modify, delete, or restore.
type BenchmarkPolicy struct {
	GraderPaths    []string
	ProtectedPaths []string
}

// Enabled reports whether benchmark protections are active.
func (p *BenchmarkPolicy) Enabled() bool {
	return p != nil
}

// Validate checks the policy's additional protected paths.
func (p *BenchmarkPolicy) Validate() error {
	if p == nil {
		return nil
	}
	for _, paths := range [][]string{p.GraderPaths, p.ProtectedPaths} {
		for _, name := range paths {
			if err := validateRelativePath(name); err != nil {
				return fmt.Errorf("benchmark protected path %q: %w", name, err)
			}
			if filepath.Clean(name) == "." {
				return fmt.Errorf("benchmark protected path %q is empty", name)
			}
		}
	}
	return nil
}

// MutationApproval records the policy decision for one file mutation.
type MutationApproval struct {
	Path          string
	AbsPath       string
	paths         []string
	protected     bool
	candidateTest bool
	tests         []string
}

// ApproveMutation resolves a mutation target and applies benchmark protections.
// Outside benchmark mode, protected existing files are allowed and journaled. A mock-up
// is neither protected nor a test, whatever its name is.
func (e *Env) ApproveMutation(name string) (MutationApproval, error) {
	approval, err := e.resolveMutation(name)
	if err != nil {
		return MutationApproval{}, err
	}
	if !e.BenchmarkPolicy.Enabled() && !slices.ContainsFunc(approval.paths, func(p string) bool { return !mockup.Named(p) }) {
		return approval, nil
	}
	existed, err := pathExists(approval.AbsPath)
	if err != nil {
		return MutationApproval{}, err
	}
	candidateTest, protectedTest := e.classifyTestPaths(approval.paths, existed)
	approval.candidateTest = candidateTest
	for _, name := range approval.paths {
		if e.TestPaths.Match(name) {
			approval.tests = append(approval.tests, name)
		}
	}
	protected := protectedTest || e.alwaysProtected(approval.paths)
	if e.BenchmarkPolicy.Enabled() {
		if protected {
			return MutationApproval{}, fmt.Errorf("path is protected by benchmark policy: %s", approval.Path)
		}
		return approval, nil
	}
	approval.protected = existed && protected
	return approval, nil
}

// resolveMutation resolves name to its lexical and symlink-free workspace paths.
func (e *Env) resolveMutation(name string) (MutationApproval, error) {
	if err := e.BenchmarkPolicy.Validate(); err != nil {
		return MutationApproval{}, err
	}
	abs, err := ResolveWorkspacePath(e.Workspace, name)
	if err != nil {
		return MutationApproval{}, err
	}
	rel, err := filepath.Rel(e.Workspace.Root(), abs)
	if err != nil {
		return MutationApproval{}, err
	}
	rel = normalizePolicyPath(rel)
	if rel == "." {
		return MutationApproval{}, fmt.Errorf("workspace root cannot be mutated")
	}
	canonical, err := canonicalRelativePath(e.Workspace.Root(), abs)
	if err != nil {
		return MutationApproval{}, err
	}
	paths := appendUniquePath(appendUniquePath(nil, rel), canonical)
	return MutationApproval{Path: rel, AbsPath: abs, paths: paths}, nil
}

func (e *Env) classifyTestPaths(paths []string, existed bool) (candidate, protected bool) {
	for _, name := range paths {
		if !e.TestPaths.Match(name) {
			continue
		}
		if !existed || e.Session.hasCandidateTest(name) {
			candidate = true
		} else {
			protected = true
		}
	}
	return candidate, protected
}

func (e *Env) alwaysProtected(paths []string) bool {
	for _, name := range paths {
		if protectedMetadataPath(name) || verifier.ProtectedConfigPath(name) || e.BenchmarkPolicy.protects(name) {
			return true
		}
	}
	return false
}

// Record journals a successful mutation in the session.
func (a MutationApproval) Record(session *SessionState) {
	if session == nil {
		return
	}
	if a.protected {
		for _, name := range a.paths {
			session.NoteProtectedFileChange(name)
		}
		if len(a.tests) > 0 {
			session.SetProtectedTestEdit()
		}
	}
	if a.candidateTest {
		for _, name := range a.tests {
			session.NoteCandidateTestFile(name)
		}
	}
}

// NoteProtectedFileChange records a changed protected path exactly once.
func (s *SessionState) NoteProtectedFileChange(name string) {
	if s == nil {
		return
	}
	s.ProtectedFilesChanged = appendUniquePath(s.ProtectedFilesChanged, name)
}

// NoteCandidateTestFile records a candidate-authored test path exactly once.
func (s *SessionState) NoteCandidateTestFile(name string) {
	if s == nil {
		return
	}
	s.CandidateTestFiles = appendUniquePath(s.CandidateTestFiles, name)
}

func (s *SessionState) hasCandidateTest(name string) bool {
	if s == nil {
		return false
	}
	name = normalizePolicyPath(name)
	for _, candidate := range s.CandidateTestFiles {
		if candidate == name {
			return true
		}
	}
	return false
}

func (p *BenchmarkPolicy) protects(name string) bool {
	if p == nil {
		return false
	}
	for _, paths := range [][]string{p.GraderPaths, p.ProtectedPaths} {
		for _, protected := range paths {
			protected = normalizePolicyPath(protected)
			if name == protected || strings.HasPrefix(name, protected+"/") {
				return true
			}
		}
	}
	return false
}

func protectedMetadataPath(name string) bool {
	for _, part := range strings.Split(normalizePolicyPath(name), "/") {
		if strings.EqualFold(part, ".git") || strings.EqualFold(part, ".muxon") {
			return true
		}
	}
	return false
}

func pathExists(name string) (bool, error) {
	_, err := os.Lstat(name)
	if err == nil {
		return true, nil
	}
	if os.IsNotExist(err) {
		return false, nil
	}
	return false, err
}

func normalizePolicyPath(name string) string {
	return path.Clean(filepath.ToSlash(name))
}

func appendUniquePath(paths []string, name string) []string {
	name = normalizePolicyPath(name)
	for _, existing := range paths {
		if existing == name {
			return paths
		}
	}
	return append(paths, name)
}
