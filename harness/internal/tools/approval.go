package tools

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"
)

// Decision is the user's answer to a [CommandRequest]. The zero value denies it.
type Decision int

const (
	Deny Decision = iota
	AllowOnce
	// AllowSession also allows the same argv in the same directory for the rest of
	// the session.
	AllowSession
	// AllowAll turns auto mode on. It denies the command unless
	// [CommandRequest.MayAllowAll] is set.
	AllowAll
)

// CommandRequest asks the user whether a command may run.
type CommandRequest struct {
	Argv []string
	// Dir is a slash-separated path from the workspace root, "." for the root.
	Dir string
	// WebContent is set when content from the web has entered the goal, because it
	// may have steered the model.
	WebContent bool
	// MayAllowAll reports whether [AllowAll] is offered.
	MayAllowAll bool
}

// CommandAnswer is the user's reply to a [CommandRequest].
type CommandAnswer struct {
	Decision Decision
	// Comment tells the model why the command was denied or what to do instead.
	Comment string
}

// CommandApprovals remembers what the user allowed for the session: single
// commands, matched by the same arguments in the same directory, or every command
// (auto mode). It is safe for concurrent use, so the user can switch auto mode
// while a goal runs. The zero value asks for each command and does not offer auto
// mode.
type CommandApprovals struct {
	mu       sync.Mutex
	allowed  map[string]bool
	mayAuto  bool
	autoMode bool
}

// NewCommandApprovals returns approvals that can be switched to auto mode if
// mayAuto is set.
func NewCommandApprovals(mayAuto bool) *CommandApprovals {
	return &CommandApprovals{mayAuto: mayAuto}
}

// MayAuto reports whether auto mode can be turned on.
func (c *CommandApprovals) MayAuto() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mayAuto
}

// Auto reports whether commands run without asking.
func (c *CommandApprovals) Auto() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autoMode
}

// SetAuto turns auto mode on or off and reports whether it now has that value.
// It stays off when auto mode is not allowed.
func (c *CommandApprovals) SetAuto(on bool) bool {
	if c == nil {
		return !on
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.autoMode = on && c.mayAuto
	return c.autoMode == on
}

func (c *CommandApprovals) allow(key string) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.allowed == nil {
		c.allowed = make(map[string]bool)
	}
	c.allowed[key] = true
}

func (c *CommandApprovals) has(key string) bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.allowed[key]
}

// ApproveCommand returns nil when argv may run in dir, a slash-separated path
// from the workspace root. It asks the user unless commands are auto-approved,
// auto mode is on or this one was allowed for the session. Once web content has
// entered the goal it always asks, because that content may have steered the model.
func (e *Env) ApproveCommand(ctx context.Context, dir string, argv []string) error {
	tainted := e.Session != nil && e.Session.Tainted
	command := FormatCommand(argv)
	key := dir + "\x00" + command
	if !tainted && (e.AutoApprove || e.Approvals.Auto() || e.Approvals.has(key)) {
		return nil
	}
	if e.AskCommand == nil {
		return errors.New("this command needs the user's approval, and no user is present")
	}
	req := CommandRequest{
		Argv: append([]string(nil), argv...), Dir: dir,
		WebContent: tainted, MayAllowAll: !tainted && e.Approvals.MayAuto(),
	}
	answer, err := e.AskCommand(ctx, req)
	if err != nil {
		return fmt.Errorf("ask for approval: %w", err)
	}
	switch {
	case answer.Decision == AllowOnce:
		return nil
	case answer.Decision == AllowSession:
		e.Approvals.allow(key)
		return nil
	case answer.Decision == AllowAll && req.MayAllowAll:
		e.Approvals.SetAuto(true)
		return nil
	}
	if comment := strings.TrimSpace(answer.Comment); comment != "" {
		return fmt.Errorf("the user did not allow this command and said: %s", comment)
	}
	return errors.New("the user did not allow this command; do not run it again")
}

var plainArg = regexp.MustCompile(`^[A-Za-z0-9_@%+=:,./\\~^-]+$`)

// FormatCommand renders argv on one line. Arguments with spaces, control
// characters or non-ASCII characters are quoted and escaped, so that the user
// sees exactly what would run.
func FormatCommand(argv []string) string {
	parts := make([]string, len(argv))
	for i, arg := range argv {
		if plainArg.MatchString(arg) {
			parts[i] = arg
		} else {
			parts[i] = strconv.QuoteToASCII(arg)
		}
	}
	return strings.Join(parts, " ")
}
