package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
)

// Result is returned to the model from a tool.
type Result struct {
	OK            bool
	Text          string
	ApplyStrategy string
	// Images are pictures that go with the text. The text has to be enough for a model
	// that sees none.
	Images []provider.Image
	// Live is set when the same call can return something else next time although
	// nothing in the workspace changed, such as the output of a running program. Such
	// a call may be repeated and never counts as a loop.
	Live bool
}

// WorkspaceOps is implemented by workspace.Workspace.
type WorkspaceOps interface {
	Root() string
	Resolve(string) (string, error)
	ReadFile(string) ([]byte, error)
	WriteFile(string, []byte) error
	CheckFresh(string) error
	// Seen reports whether the file was read or written in this goal.
	Seen(string) bool
	NoteRead(string, []byte)
	NoteReadRange(string, []byte, int, int)
	NoteMutation(paths ...string)
	Changed() bool
	// ChangedMockups returns the names of the mock-ups that changed and still exist, each
	// with the revision of its last change.
	ChangedMockups() map[string]int
	Files() (map[string]string, error)
}

// Checkpoints saves files before tools change them. See package checkpoint.
type Checkpoints interface {
	Save(paths ...string) error
	SaveMove(from, to string) error
	BeforeCommand(ctx context.Context)
	AfterCommand(ctx context.Context, created, changed []string, listErr error) error
	Latest() ([]string, error)
	Undo() (UndoResult, error)
}

// UndoResult is what an undo did.
type UndoResult struct {
	Restored []string
	// Unsaved are changed files that there is no earlier copy of.
	Unsaved []string
	// Kept is the folder with the versions that were undone. It is empty when
	// there are none.
	Kept string
}

// Env is per-run tool execution context.
type Env struct {
	Workspace       WorkspaceOps
	Trusted         bool
	Session         *SessionState
	Policy          *security.Policy
	Ignore          *security.IgnoreRules
	BenchmarkPolicy *BenchmarkPolicy
	Headless        bool
	AllowGitCommit  bool
	FilterCommand   string
	// TestPaths says which files are tests. Nil uses the naming conventions.
	TestPaths *verifier.TestPaths
	// AutoApprove runs model commands and opens sites without asking. See
	// [Env.ApproveCommand] and [Env.ApproveSite].
	AutoApprove bool
	// Approvals remembers the commands and sites the user allowed for the session.
	Approvals *Approvals
	// UseSecrets lets commands and websites get the user's secrets, each after the user allowed
	// it. It is false when no user is present.
	UseSecrets bool
	// ScrubKeys names environment variables that hold provider keys.
	ScrubKeys []string
	// CommandEnv are variables that the commands of the model get in addition, as "NAME=value".
	CommandEnv []string
	// Checkpoints makes changes undoable. Nil when the caller doesn't need that.
	Checkpoints Checkpoints
	// Skills are what the goal can load and has loaded. Nil when there are none.
	Skills *skills.Set
	// CommandTimeout bounds the project's own commands. Zero means
	// [verifier.DefaultTimeout].
	CommandTimeout time.Duration
	// SavePicture stores a PNG in the folder of the session and returns its path from the
	// workspace. Nil when the caller keeps no pictures.
	SavePicture func(png []byte) (string, error)
	// AskUser blocks until the interactive user answers. Nil when no user is present.
	AskUser func(ctx context.Context, question string, choices []string) (string, error)
	// AskCommand blocks until the user decides about a command. Nil when no user is
	// present.
	AskCommand func(context.Context, CommandRequest) (Answer, error)
	// AskSite blocks until the user decides about a site. Nil when no user is present.
	AskSite func(context.Context, SiteRequest) (Answer, error)
	// ShowPreview shows a file of the workspace to the user, and returns its address. Nil when
	// no user is present.
	ShowPreview func(ctx context.Context, path string) (url string, err error)
	// KeepShown stores a file as a document of the project before it is shown. Nil means that
	// it is not stored.
	KeepShown func(ctx context.Context, path string) error
	// TakeTurn waits until a command that may run for limit has its turn, and returns what
	// ends the turn. Nil means that commands never wait.
	TakeTurn TakeTurn
}

// TakeTurn waits until a command may start that may run for limit. The caller must call
// release when the command has ended. The error is that of ctx.
type TakeTurn func(ctx context.Context, argv []string, limit time.Duration) (release func(), err error)

// Wait is t, which may be nil.
func (t TakeTurn) Wait(ctx context.Context, argv []string, limit time.Duration) (release func(), err error) {
	if t == nil {
		return func() {}, nil
	}
	return t(ctx, argv, limit)
}

// EnsureSecurity fills default policy/ignore when unset.
func (e *Env) EnsureSecurity() error {
	if e.Policy == nil {
		e.Policy = security.NewPolicy()
	}
	if e.Ignore == nil && e.Workspace != nil {
		ign, err := security.LoadIgnore(e.Workspace.Root(), e.Policy)
		if err != nil {
			return err
		}
		e.Ignore = ign
	}
	return nil
}

// SaveCheckpoint copies paths so that the change that follows can be undone.
func (e *Env) SaveCheckpoint(paths ...string) error {
	if e.Checkpoints == nil {
		return nil
	}
	return e.Checkpoints.Save(paths...)
}

// ProjectCommandTimeout is how long one of the project's own commands may run.
func (e *Env) ProjectCommandTimeout() time.Duration {
	if e.CommandTimeout > 0 {
		return e.CommandTimeout
	}
	return verifier.DefaultTimeout
}

// PickedTests is the model's choice of tests that cover its change.
type PickedTests struct {
	// Tests are filters for the filter command of the project. Without one, Command runs
	// the tests.
	Tests   []string
	Command string
	// Reason says why the model chose these.
	Reason string
}

// Empty reports whether nothing was picked.
func (p PickedTests) Empty() bool { return len(p.Tests) == 0 && p.Command == "" }

// SessionState holds cross-tool session flags.
type SessionState struct {
	PendingVerify       bool
	FinishSummary       string
	VerifyProposal      string
	PreexistingFailures bool
	// AffectedProposal is the command for affected tests that the model found.
	AffectedProposal string
	// Picked are the tests that the model chose, for a check that is too slow.
	Picked                 PickedTests
	OpenTodos              []string
	AskUserUsed            int
	ProtectedTestEdit      bool
	ProtectedFilesChanged  []string
	CandidateTestFiles     []string
	VerifyAttempts         int
	ToolRounds             int
	EscalationsUsed        int
	ConsecutiveVerifyFails int
	EverVerifyPassed       bool
	// CommandsRun counts model commands that started, whether or not they changed files.
	CommandsRun int
	// Tainted is set once web content enters the goal. Commands and new sites then
	// always need approval. Tools set it with [SessionState.Taint].
	Tainted bool
	// OnTaint is called when Tainted is set. Nil when the caller doesn't need that.
	OnTaint func()
	// reviews are the mock-ups that the goal works on, by name. See [Env.MissingReview].
	reviews map[string]mockupReview
}

// Taint marks that content from the web has entered the goal.
func (s *SessionState) Taint() {
	if s == nil || s.Tainted {
		return
	}
	s.Tainted = true
	if s.OnTaint != nil {
		s.OnTaint()
	}
}

// SetProtectedTestEdit marks that a protected test file was edited.
func (s *SessionState) SetProtectedTestEdit() {
	if s != nil {
		s.ProtectedTestEdit = true
	}
}

// Tool implements one harness tool.
type Tool interface {
	Name() string
	Spec() Spec
	Run(ctx context.Context, env *Env, args json.RawMessage) (Result, error)
}

// Spec describes a tool for the model.
type Spec struct {
	Name        string
	Description string
	Parameters  json.RawMessage
}

// Registry holds registered tools.
type Registry struct {
	byName map[string]Tool
	order  []string
}

// NewRegistry creates an empty registry.
func NewRegistry() *Registry {
	return &Registry{byName: make(map[string]Tool)}
}

// Register adds a tool.
func (r *Registry) Register(t Tool) {
	name := t.Name()
	if _, ok := r.byName[name]; !ok {
		r.order = append(r.order, name)
	}
	r.byName[name] = t
}

// Get returns a tool by name.
func (r *Registry) Get(name string) (Tool, error) {
	t, ok := r.byName[name]
	if !ok {
		return nil, fmt.Errorf("unknown tool %q", name)
	}
	return t, nil
}

// Names returns registered tool names in order.
func (r *Registry) Names() []string {
	return append([]string(nil), r.order...)
}

// Specs returns tool specs for native protocol.
func (r *Registry) Specs() []Spec {
	out := make([]Spec, 0, len(r.order))
	for _, n := range r.order {
		out = append(out, r.byName[n].Spec())
	}
	return out
}
