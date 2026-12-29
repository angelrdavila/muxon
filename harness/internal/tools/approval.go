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

// Answers offered when a command needs the user's approval.
const (
	AllowOnce    = "Allow once"
	AllowSession = "Allow this command for the session"
	DenyCommand  = "Don't run it"
)

// CommandApprovals remembers commands the user allowed for the session. Only the
// same arguments in the same directory match. The zero value is ready to use.
type CommandApprovals struct {
	mu      sync.Mutex
	allowed map[string]bool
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
// from the workspace root. It asks the user unless commands are auto-approved or
// this one was allowed for the session. Once web content has entered the goal it
// always asks, because that content may have steered the model.
func (e *Env) ApproveCommand(ctx context.Context, dir string, argv []string) error {
	tainted := e.Session != nil && e.Session.Tainted
	command := FormatCommand(argv)
	key := dir + "\x00" + command
	if !tainted && (e.AutoApprove || e.Approvals.has(key)) {
		return nil
	}
	if e.AskUser == nil {
		return errors.New("this command needs the user's approval, and no user is present")
	}
	question := "Run this command?\n\n  " + command + "\n"
	if dir != "." {
		question += "  in " + FormatCommand([]string{dir}) + "\n"
	}
	if tainted {
		question += "\nThe model has read content from the web, so check this command carefully.\n"
	}
	answer, err := e.AskUser(ctx, question, []string{AllowOnce, AllowSession, DenyCommand})
	if err != nil {
		return fmt.Errorf("ask for approval: %w", err)
	}
	answer = strings.TrimSpace(answer)
	switch {
	case answer == AllowOnce, strings.EqualFold(answer, "y"), strings.EqualFold(answer, "yes"):
		return nil
	case answer == AllowSession:
		e.Approvals.allow(key)
		return nil
	case answer == "", answer == DenyCommand:
		return errors.New("the user did not allow this command; do not run it again")
	default:
		return fmt.Errorf("the user did not allow this command and said: %s", answer)
	}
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
