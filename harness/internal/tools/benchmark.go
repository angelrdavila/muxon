package tools

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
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
}

// ApproveMutation resolves a mutation target and applies benchmark protections.
// Outside benchmark mode, protected existing files are allowed and journaled.
func (e *Env) ApproveMutation(name string) (MutationApproval, error) {
	approval := MutationApproval{}
	if err := e.BenchmarkPolicy.Validate(); err != nil {
		return approval, err
	}
	abs, err := ResolveWorkspacePath(e.Workspace, name)
	if err != nil {
		return approval, err
	}
	rel, err := filepath.Rel(e.Workspace.Root(), abs)
	if err != nil {
		return approval, err
	}
	rel = normalizePolicyPath(rel)
	if rel == "." {
		return approval, fmt.Errorf("workspace root cannot be mutated")
	}
	canonical, err := canonicalRelativePath(e.Workspace.Root(), abs)
	if err != nil {
		return approval, err
	}
	approval.Path = rel
	approval.AbsPath = abs
	approval.paths = appendUniquePath(nil, rel)
	approval.paths = appendUniquePath(approval.paths, canonical)

	existed, err := pathExists(abs)
	if err != nil {
		return MutationApproval{}, err
	}
	candidateTest := false
	protectedTest := false
	for _, candidatePath := range approval.paths {
		isTest := verifier.ProtectedTestPath(candidatePath)
		if !isTest {
			continue
		}
		isCandidate := !existed || e.Session.hasCandidateTest(candidatePath)
		candidateTest = candidateTest || isCandidate
		protectedTest = protectedTest || (existed && !isCandidate)
	}
	approval.candidateTest = candidateTest

	alwaysProtected := false
	for _, candidatePath := range approval.paths {
		alwaysProtected = alwaysProtected || protectedMetadataPath(candidatePath) ||
			verifier.ProtectedConfigPath(candidatePath) || e.BenchmarkPolicy.protects(candidatePath)
	}
	if e.BenchmarkPolicy.Enabled() {
		approval.protected = alwaysProtected || protectedTest
		if approval.protected {
			return MutationApproval{}, fmt.Errorf("path is protected by benchmark policy: %s", rel)
		}
		return approval, nil
	}
	approval.protected = existed && (alwaysProtected || protectedTest)
	return approval, nil
}

// Record journals a successful mutation in the session.
func (a MutationApproval) Record(session *SessionState) {
	if session == nil {
		return
	}
	if a.protected {
		for _, name := range a.paths {
			session.NoteProtectedFileChange(name)
			if verifier.ProtectedTestPath(name) {
				session.SetProtectedTestEdit()
			}
		}
	}
	if a.candidateTest {
		for _, name := range a.paths {
			if verifier.ProtectedTestPath(name) {
				session.NoteCandidateTestFile(name)
			}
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
