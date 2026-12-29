package tools

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
)

// Result is returned to the model from a tool.
type Result struct {
	OK            bool
	Text          string
	ApplyStrategy string
}

// WorkspaceOps is implemented by workspace.Workspace.
type WorkspaceOps interface {
	Root() string
	Resolve(string) (string, error)
	ReadFile(string) ([]byte, error)
	WriteFile(string, []byte) error
	CheckFresh(string) error
	NoteRead(string, []byte)
	NoteReadRange(string, []byte, int, int)
	NoteMutation()
	Changed() bool
	Files() (map[string]string, error)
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
	// AutoApprove runs model commands without asking. See [Env.ApproveCommand].
	AutoApprove bool
	// Approvals remembers the commands the user allowed for the session.
	Approvals *CommandApprovals
	// ScrubKeys names environment variables that hold provider keys.
	ScrubKeys []string
	// AskUser blocks until the interactive user answers. Nil when no user is present.
	AskUser func(ctx context.Context, question string, choices []string) (string, error)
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

// SessionState holds cross-tool session flags.
type SessionState struct {
	PendingVerify          bool
	FinishSummary          string
	VerifyProposal         string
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
	Checkpoints            []string
	// CommandsRun counts model commands that started, whether or not they changed files.
	CommandsRun int
	// Tainted is set once web content enters the goal. Commands then always need approval.
	Tainted bool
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
