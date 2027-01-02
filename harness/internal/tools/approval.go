package tools

import (
	"context"
	"errors"
	"fmt"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/security"
)

// Decision is the user's answer to a [CommandRequest] or a [SiteRequest]. The zero
// value denies it.
type Decision int

const (
	Deny Decision = iota
	AllowOnce
	// AllowSession also allows the same argv in the same directory with the same secrets, or
	// the same site, for the rest of the session.
	AllowSession
	// AllowAll turns auto mode on. It denies the request unless its MayAllowAll is
	// set.
	AllowAll
)

// CommandRequest asks the user whether a command may run.
type CommandRequest struct {
	Argv []string
	// Dir is a slash-separated path from the workspace root, "." for the root.
	Dir string
	// Secrets are the names of the user's secrets that the command would get.
	Secrets []string
	// WebContent is set when content from the web has entered the goal, because it
	// may have steered the model.
	WebContent bool
	// MayAllowAll reports whether [AllowAll] is offered.
	MayAllowAll bool
}

// SiteRequest asks the user whether the model may open a site, or type a secret there.
type SiteRequest struct {
	Address security.Address
	// Secret is the name of the secret that would be typed into Field, which is what the page
	// calls it. Page is the site of the page that shows the field, when that is another one.
	Secret, Field, Page string
	// WebContent is set when content from the web has entered the goal, because it
	// may have steered the model.
	WebContent bool
	// MayAllowAll reports whether [AllowAll] is offered.
	MayAllowAll bool
}

// Answer is the user's reply to a [CommandRequest] or a [SiteRequest].
type Answer struct {
	Decision Decision
	// Comment tells the model why the request was denied or what to do instead.
	Comment string
}

// Approvals remembers what the user allowed for the session: single commands, matched
// by the same arguments in the same directory with the same secrets, single sites, or everything (auto
// mode). It is safe for concurrent use, so the user can switch auto mode while a goal
// runs. The zero value asks each time and does not offer auto mode.
type Approvals struct {
	mu       sync.Mutex
	allowed  map[approvalKey]bool
	mayAuto  bool
	autoMode bool
}

// approvalKey is a command in a directory with the secrets that it gets, or a site, or a secret
// for a site.
type approvalKey struct{ dir, command, secrets, site string }

// NewApprovals returns approvals that can be switched to auto mode if
// mayAuto is set.
func NewApprovals(mayAuto bool) *Approvals {
	return &Approvals{mayAuto: mayAuto}
}

// MayAuto reports whether auto mode can be turned on.
func (c *Approvals) MayAuto() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.mayAuto
}

// Auto reports whether commands run and sites open without asking.
func (c *Approvals) Auto() bool {
	if c == nil {
		return false
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.autoMode
}

// SetAuto turns auto mode on or off and reports whether it now has that value.
// It stays off when auto mode is not allowed.
func (c *Approvals) SetAuto(on bool) bool {
	if c == nil {
		return !on
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	c.autoMode = on && c.mayAuto
	return c.autoMode == on
}

func (c *Approvals) allow(key approvalKey) {
	if c == nil {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.allowed == nil {
		c.allowed = make(map[approvalKey]bool)
	}
	c.allowed[key] = true
}

func (c *Approvals) has(key approvalKey) bool {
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
//
// A command that gets secrets, which are their sorted names, needs the user's decision about
// exactly that, so neither auto-approval nor auto mode covers it.
func (e *Env) ApproveCommand(ctx context.Context, dir string, argv []string, secrets ...string) error {
	tainted := e.Session != nil && e.Session.Tainted
	key := approvalKey{dir: dir, command: FormatCommand(argv), secrets: strings.Join(secrets, " ")}
	anything := len(secrets) == 0 && (e.AutoApprove || e.Approvals.Auto())
	if !tainted && (anything || e.Approvals.has(key)) {
		return nil
	}
	if e.AskCommand == nil {
		return errors.New("this command needs the user's approval, and no user is present")
	}
	req := CommandRequest{
		Argv: append([]string(nil), argv...), Dir: dir, Secrets: secrets,
		WebContent: tainted, MayAllowAll: !tainted && len(secrets) == 0 && e.Approvals.MayAuto(),
	}
	answer, err := e.AskCommand(ctx, req)
	if err != nil {
		return fmt.Errorf("ask for approval: %w", err)
	}
	if e.Approvals.settle(answer, key, req.MayAllowAll) {
		return nil
	}
	return refusal(answer, "this command", "do not run it again")
}

// ApproveSite returns nil when the site of address may be opened. It asks the user
// unless the site was allowed for the session, sites are auto-approved or auto mode is
// on. Once web content has entered the goal only a site that the user allowed for the
// session opens without asking, because that content may have steered the model.
func (e *Env) ApproveSite(ctx context.Context, address security.Address) error {
	tainted := e.Session != nil && e.Session.Tainted
	site := address.Site()
	key := approvalKey{site: site}
	if e.Approvals.has(key) || !tainted && (e.AutoApprove || e.Approvals.Auto()) {
		return nil
	}
	if e.AskSite == nil {
		return fmt.Errorf("opening %s needs the user's approval, and no user is present", site)
	}
	req := SiteRequest{Address: address, WebContent: tainted, MayAllowAll: !tainted && e.Approvals.MayAuto()}
	answer, err := e.AskSite(ctx, req)
	if err != nil {
		return fmt.Errorf("ask for approval: %w", err)
	}
	if e.Approvals.settle(answer, key, req.MayAllowAll) {
		return nil
	}
	return refusal(answer, "opening "+site, "do not open it again")
}

// ApproveSecret returns nil when the secret of req may be typed on the site of its address. The
// user decides about exactly that, so neither auto-approval, auto mode nor an approval of the
// site covers it. It asks unless it was allowed for the session, and always once web content
// has entered the goal.
func (e *Env) ApproveSecret(ctx context.Context, req SiteRequest) error {
	what := "typing the secret " + req.Secret + " on " + req.Address.Site()
	if e.AskSite == nil || !e.UseSecrets {
		return fmt.Errorf("%s needs the user's approval, and no user is present", what)
	}
	req.WebContent, req.MayAllowAll = e.Session != nil && e.Session.Tainted, false
	key := approvalKey{site: req.Address.Site(), secrets: req.Secret}
	if !req.WebContent && e.Approvals.has(key) {
		return nil
	}
	answer, err := e.AskSite(ctx, req)
	if err != nil {
		return fmt.Errorf("ask for approval: %w", err)
	}
	if e.Approvals.settle(answer, key, false) {
		return nil
	}
	return refusal(answer, what, "do not try it again")
}

// settle reports whether answer allows the request, and remembers what it allows
// beyond that.
func (c *Approvals) settle(answer Answer, key approvalKey, mayAllowAll bool) bool {
	switch {
	case answer.Decision == AllowOnce:
		return true
	case answer.Decision == AllowSession:
		c.allow(key)
		return true
	case answer.Decision == AllowAll && mayAllowAll:
		c.SetAuto(true)
		return true
	}
	return false
}

func refusal(answer Answer, what, advice string) error {
	if comment := strings.TrimSpace(answer.Comment); comment != "" {
		return fmt.Errorf("the user did not allow %s and said: %s", what, comment)
	}
	return fmt.Errorf("the user did not allow %s; %s", what, advice)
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
