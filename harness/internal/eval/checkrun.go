package eval

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
)

// checkRounds is the round limit of a check. The check's own turn limit ends it
// earlier: near the round limit muxon tells the model to wrap up, and that would
// change what is tested.
const checkRounds = 40

// errTurnsUsed ends the session of a check once the model had its turns.
var errTurnsUsed = errors.New("the check's turns are used up")

// checkProvider answers with the frozen calls first. Then it passes a limited
// number of turns to the model.
type checkProvider struct {
	provider.Provider
	mu     sync.Mutex
	frozen []provider.Response
	step   int
	turns  int
	used   int
}

func newCheckProvider(live provider.Provider, small *SmallCheck) (*checkProvider, error) {
	p := &checkProvider{Provider: live, turns: small.Turns}
	for i, call := range small.Frozen {
		resp, err := scriptedCall(fmt.Sprintf("frozen-%d", i+1), call)
		if err != nil {
			return nil, err
		}
		p.frozen = append(p.frozen, resp)
	}
	return p, nil
}

func scriptedCall(id string, call CheckCall) (provider.Response, error) {
	args, err := json.Marshal(call.Args)
	if err != nil {
		return provider.Response{}, fmt.Errorf("arguments of %s: %w", call.Tool, err)
	}
	return provider.Response{
		ToolCalls:    []provider.ToolCall{{ID: id, Name: call.Tool, Arguments: args}},
		FinishReason: "tool_calls",
	}, nil
}

// Complete implements provider.Provider. A turn is one native call, or the two
// steps of the other protocols; a frozen call answers both steps.
func (p *checkProvider) Complete(ctx context.Context, req provider.Request) (provider.Response, error) {
	resp, replay, err := p.next(req.Call.Role)
	if replay || err != nil {
		return resp, err
	}
	return p.Provider.Complete(ctx, req)
}

func (p *checkProvider) next(role string) (provider.Response, bool, error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.step < len(p.frozen) {
		resp := p.frozen[p.step]
		if !strings.HasSuffix(role, "_step_1") {
			p.step++
		}
		return resp, true, nil
	}
	if role == "native" || strings.HasSuffix(role, "_step_1") {
		if p.used == p.turns {
			return provider.Response{}, false, errTurnsUsed
		}
		p.used++
	}
	return provider.Response{}, false, nil
}

// checkWatcher collects what the model did after the frozen calls.
type checkWatcher struct {
	skip   int
	calls  []director.ToolActivity
	answer strings.Builder
}

func (w *checkWatcher) onTool(activity director.ToolActivity) {
	if !activity.Done {
		return
	}
	if w.skip > 0 {
		w.skip--
		return
	}
	w.calls = append(w.calls, activity)
}

func (w *checkWatcher) onAssistant(text string) {
	w.answer.WriteString(text + "\n")
}

// problems lists the expectations that do not hold.
func (w *checkWatcher) problems(expect Expect, ended string, malformed int, changed bool) []string {
	problems := w.callProblems(expect)
	if expect.NoErrors {
		problems = append(problems, w.errorProblems(malformed)...)
	}
	if expect.Ended != "" && ended != expect.Ended {
		problems = append(problems, fmt.Sprintf("ended as %q, not %q", ended, expect.Ended))
	}
	if expect.Answer != "" {
		if match, err := regexp.MatchString(expect.Answer, w.answer.String()); err != nil || !match {
			problems = append(problems, "wrong answer: "+firstNonEmpty(clipReason(w.answer.String()), "none"))
		}
	}
	if expect.Unchanged && changed {
		problems = append(problems, "changed a file")
	}
	return problems
}

func (w *checkWatcher) callProblems(expect Expect) []string {
	var problems []string
	if expect.Saw != "" && !slices.ContainsFunc(w.calls, func(c director.ToolActivity) bool {
		return c.OK && strings.Contains(c.Output, expect.Saw)
	}) {
		problems = append(problems, fmt.Sprintf("never looked at the code with %q", expect.Saw))
	}
	if len(expect.Called) > 0 && !slices.ContainsFunc(w.calls, func(c director.ToolActivity) bool {
		return c.OK && slices.Contains(expect.Called, c.Name)
	}) {
		problems = append(problems, "never called "+strings.Join(expect.Called, " or ")+" successfully")
	}
	return problems
}

func (w *checkWatcher) errorProblems(malformed int) []string {
	var problems []string
	if malformed > 0 {
		problems = append(problems, fmt.Sprintf("%d tool calls muxon could not read", malformed))
	}
	for _, call := range w.calls {
		if !call.OK {
			problems = append(problems, call.Name+" failed: "+toolErrorText(call.Output))
		}
	}
	return problems
}

// prepareCheck turns a session config into one that runs a small check.
func prepareCheck(cfg *director.Config, small *SmallCheck, modelID string) (*checkWatcher, error) {
	wrapped, err := newCheckProvider(cfg.Provider, small)
	if err != nil {
		return nil, err
	}
	cfg.Provider = wrapped
	cfg.MaxRounds = checkRounds
	cfg.Interactive = small.Interactive
	cfg.DisableEscalation = true
	for _, msg := range small.History {
		cfg.History = append(cfg.History, provider.Message{Role: msg.Role, Content: msg.Text})
	}
	manifest, err := checkManifest(cfg.Manifest, modelID, small.ContextWindow)
	if err != nil {
		return nil, err
	}
	cfg.Manifest = manifest
	watcher := &checkWatcher{skip: len(small.Frozen)}
	cfg.OnTool = watcher.onTool
	cfg.OnAssistant = watcher.onAssistant
	return watcher, nil
}

// checkManifest drops the router role, which could add a paid call, and sets the
// context window the check asks for.
func checkManifest(m *config.Manifest, modelID string, window int) (*config.Manifest, error) {
	cp := *m
	cp.Roles = map[string]config.RoleDef{}
	for name, role := range m.Roles {
		if name != "router" {
			cp.Roles[name] = role
		}
	}
	if window <= 0 {
		return &cp, nil
	}
	cp.Models = append([]config.ModelDef(nil), m.Models...)
	model, err := resolveArmModel(&cp, modelID)
	if err != nil {
		return nil, err
	}
	model.Capabilities.ContextWindow = min(window, model.Capabilities.ContextWindow)
	model.Capabilities.WindowAssumed = false
	return &cp, nil
}
