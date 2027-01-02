package app

import (
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// Permission tiers.
const (
	PermissionEdit = "edit"
	PermissionFull = "full"
)

func newApprovals(opt SessionOptions) *tools.Approvals {
	approvals := tools.NewApprovals(config.CapPermission(PermissionFull, opt.MaxPermission) == PermissionFull)
	approvals.SetAuto(opt.Permission == PermissionFull)
	return approvals
}

// Permission is the tier of the next goal. Auto mode is the full tier.
func (s *Session) Permission() string {
	switch {
	case s.approvals.Auto():
		return PermissionFull
	case s.opt.Permission == PermissionFull:
		return PermissionEdit
	default:
		return s.opt.Permission
	}
}

// Auto reports whether commands run and sites open without asking.
func (s *Session) Auto() bool { return s.approvals.Auto() }

// SetAuto turns auto mode on or off, also for a goal that is running. Turning it on also
// approves the request that waits for the user, unless content from the web has entered
// the goal. [AutoPaused] is sent then.
func (s *Session) SetAuto(on bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	was := s.approvals.Auto()
	if !s.approvals.SetAuto(on) {
		return fmt.Errorf("auto mode is not allowed: max_permission is %s", s.opt.MaxPermission)
	}
	if !on {
		return nil
	}
	if s.webContent && !was {
		s.emitLocked(AutoPaused{})
	}
	for id, open := range s.decisions {
		if open.auto != nil {
			closeLocked(s, s.decisions, *open.auto, RequestClosed{ID: id, Answer: AllowAllLabel})
		}
	}
	return nil
}

// AutoPaused is sent when auto mode is on but the running goal asks anyway, because
// content from the web has entered it and may have steered the model.
type AutoPaused struct{}

func (AutoPaused) sessionEvent() {}

// Describe says why muxon asks and until when.
func (AutoPaused) Describe() string {
	return "Auto mode is paused: the model has read content from the web, so muxon asks before each command and new site until this goal ends."
}

// AutoPaused reports whether auto mode is on but the running goal asks anyway. See the
// event [AutoPaused].
func (s *Session) AutoPaused() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.webContent && s.approvals.Auto()
}

func (s *Session) onWebContent() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.webContent = true
	if s.approvals.Auto() {
		s.emitLocked(AutoPaused{})
	}
}

// Trusted reports whether goals may run in the workspace.
func (s *Session) Trusted() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.trusted
}

// TrustOnce lets goals run in the workspace until the session ends.
func (s *Session) TrustOnce() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.trusted = true
}

// Trust is TrustOnce and saves the choice for later sessions. The session is
// trusted even when saving fails.
func (s *Session) Trust() error {
	s.TrustOnce()
	if s.opt.NoProject != nil {
		return nil
	}
	return TrustProject(s.opt.Workspace)
}

// TrustProject saves that the user trusts a folder.
func TrustProject(folder string) error {
	return security.UpdateTrust(func(s *security.TrustStore) {
		s.AddRootWithConfigHash(folder, security.HashMuxonToml(folder))
	})
}

// TrustNotice is [TrustNotice] for this session. It also says why trust in the project is not
// enough for its worktree.
func (s *Session) TrustNotice() string {
	w := s.opt.Worktree
	if w == nil || w.trusted {
		return TrustNotice
	}
	differs := trustDiffers(w.Project, w.Folder)
	if len(differs) == 0 {
		return TrustNotice
	}
	return TrustNotice + "\n\nThis worktree differs from its project " + w.Project + " in " + strings.Join(differs, ", ") + "."
}

// TrustNotice is what a user must know before trusting a workspace.
const TrustNotice = "muxon will read and edit files here and run its verify command and tools as you. Only trust code you know."
