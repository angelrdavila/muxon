package director

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/contextengine"
	"github.com/PLACEHOLDER/muxon/harness/internal/db"
	"github.com/PLACEHOLDER/muxon/harness/internal/observability"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider"
	"github.com/PLACEHOLDER/muxon/harness/internal/provider/openai"
	"github.com/PLACEHOLDER/muxon/harness/internal/router"
	"github.com/PLACEHOLDER/muxon/harness/internal/security"
	"github.com/PLACEHOLDER/muxon/harness/internal/toolcall"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools/impl"
	"github.com/PLACEHOLDER/muxon/harness/internal/verifier"
	"github.com/PLACEHOLDER/muxon/harness/internal/workspace"
)

const defaultSessionID = "test-session"

// Outcome is the terminal session result.
type Outcome struct {
	State                 string
	Reason                string
	ExitCode              int
	History               []provider.Message
	ProtectedFilesChanged []string
	CandidateTestFiles    []string
	// VerifyCommand is the command the user supplied when none was detected.
	VerifyCommand string
}

// Config drives a director run.
type Config struct {
	Goal         string
	Workspace    string
	Trusted      bool
	MuxonVersion string
	Provider     provider.Provider
	Manifest     *config.Manifest
	MaxRounds    int
	TracePath    string
	// DatabasePath keeps this session's history in its own file instead of the
	// machine's database.
	DatabasePath        string
	SessionID           string
	Caps                SessionCaps
	VerifyCmd           string
	VerifyArgv          []string
	RegisterAllTools    bool
	WorkerModelOverride string
	EvalCellID          string
	BenchmarkPolicy     *tools.BenchmarkPolicy
	NoPlan              bool
	// Permission is the tier: read-only, edit or full. Empty means edit.
	Permission string
	// AutoApprove lets a headless session use the commands of the full tier.
	AutoApprove bool
	// Approvals carries the user's command approvals from one goal to the next.
	Approvals     *tools.CommandApprovals
	OnEvent       func(observability.Event)
	OnAssistant   func(text string)
	OnTool        func(ToolActivity)
	AskUser       func(ctx context.Context, question string, choices []string) (string, error)
	ForceEscalate bool
	// TraceToolDetails adds tool arguments, tool output and the reason text of
	// the last step to the local trace, redacted and clipped. Leave it off for
	// user sessions, so that workspace content stays out of ZDR traces.
	TraceToolDetails bool
	Interactive      bool
	History          []provider.Message
	// Ablation controls. Zero values keep the production defaults.
	EditFormat                  string
	StructuredOutput            string
	DisableSalvage              bool
	DisableCompaction           bool
	DisableLoopDetection        bool
	DisableVerificationFeedback bool
	DisableEscalation           bool
	// replaceTools overwrites tools of the same name after registration.
	replaceTools []tools.Tool
}

// ToolActivity describes one tool call for live display. OnTool receives it
// once before the tool runs (Done false) and once after (Done true). It is
// never written to the trace, so arguments and output stay out of ZDR logs
// unless Config.TraceToolDetails is set.
type ToolActivity struct {
	Name   string
	Args   json.RawMessage
	Done   bool
	OK     bool
	Output string
}

// Run executes the session state machine.
func Run(ctx context.Context, cfg Config) (Outcome, error) {
	if err := ctx.Err(); err != nil {
		return Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, nil
	}
	if err := cfg.BenchmarkPolicy.Validate(); err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	trusted := security.WorkspaceTrusted(cfg.Workspace, cfg.Trusted)
	if !trusted {
		return Outcome{State: StateFailed, Reason: "workspace_untrusted", ExitCode: 3}, nil
	}
	ws, err := workspace.Open(cfg.Workspace)
	if err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	manifest := cfg.Manifest
	if manifest == nil {
		manifest, err = config.LoadMergedManifest()
		if err != nil {
			return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
		}
	}
	workerBind, err := router.ResolveWorker(manifest, cfg.WorkerModelOverride)
	if err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	model := workerBind.Model
	activeProv := cfg.Provider
	if activeProv == nil {
		activeProv, err = router.NewProvider(workerBind)
		if err != nil {
			return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
		}
	}
	var escalatedProv provider.Provider
	var escalatedModel *config.ModelDef
	hasEscalatedRole := false
	// A company's code must not reach another provider, whatever keys the
	// developer has. The server does its own escalation.
	allowed := func(b *router.Binding) bool {
		return !workerBind.Provider.MuxonServer || b.ProviderName == workerBind.ProviderName
	}
	if eb, err := router.ResolveEscalated(manifest); err == nil && allowed(eb) {
		escalatedModel = eb.Model
		if cfg.Provider != nil {
			escalatedProv = cfg.Provider
			hasEscalatedRole = true
		} else if p, err := router.NewProvider(eb); err == nil {
			escalatedProv = p
			hasEscalatedRole = true
		}
	}
	var routerProv provider.Provider
	if rb, err := router.ResolveRole(manifest, "router"); err == nil && allowed(rb) {
		routerProv, _ = router.NewProvider(rb)
	}

	eff, _ := config.LoadEffective(ws.Root())
	uc, _ := config.LoadUserConfig()
	sid := cfg.SessionID
	if sid == "" {
		sid = defaultSessionID
	}
	traceDir := filepath.Join(ws.Root(), ".muxon", "sessions", sid)
	if err := os.MkdirAll(traceDir, 0o755); err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	traceFile := cfg.TracePath
	if traceFile == "" {
		traceFile = filepath.Join(traceDir, "trace.jsonl")
	}
	tw, err := observability.NewWriter(traceFile)
	if err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	defer tw.Close()

	database, err := openHistory(cfg.DatabasePath)
	if err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	defer database.Close()
	chatID, err := database.StartChat(db.Chat{
		SessionID: sid, Workspace: ws.Root(), Model: model.Model, Provider: model.Provider,
	})
	warnDB(err)

	session := &tools.SessionState{}
	var totals observability.UsageTotals
	var malformed int
	var loopsDetected int
	history := append([]provider.Message(nil), cfg.History...)
	if goal := strings.TrimSpace(cfg.Goal); goal != "" {
		history = append(history, provider.Message{Role: "user", Content: goal})
		warnDB(database.AppendMessages(chatID, []db.Message{{Role: "user", Content: goal}}))
	}
	var lastTurnID int64
	var userVerifyCommand string
	appendMsg := func(msg provider.Message) {
		warnDB(database.AppendMessages(chatID, []db.Message{storedMessage(msg)}))
	}

	notify := func(ev observability.Event) {
		if cfg.OnEvent != nil {
			cfg.OnEvent(ev)
		}
		if kind, ok := eventKind(ev); ok {
			payload, err := json.Marshal(ev)
			if err != nil {
				warnDB(err)
				return
			}
			warnDB(database.RecordEvent(chatID, db.Event{Kind: kind, Payload: payload}))
		}
	}
	emit := func(ev observability.Event) {
		_ = tw.Append(ev)
		notify(ev)
	}
	state := StateActing
	finish := func(o Outcome, detail string) Outcome {
		if o.State != StateDone {
			level := "error"
			if o.State == StateCancelled || o.State == StatePaused {
				level = "warn"
			}
			recordChatLog(database, chatID, level, o.Reason, "session", detail)
		}
		o.History = append([]provider.Message(nil), history...)
		o.VerifyCommand = userVerifyCommand
		o.ProtectedFilesChanged = append([]string(nil), session.ProtectedFilesChanged...)
		o.CandidateTestFiles = append([]string(nil), session.CandidateTestFiles...)
		end := observability.SessionEndEvent(o.State, o.Reason, totals, session.ToolRounds, session.VerifyAttempts, session.EscalationsUsed, malformed, loopsDetected)
		end.State = state
		if cfg.TraceToolDetails {
			end.Detail = traceText(detail)
		}
		emit(end)
		warnDB(database.FinishChat(chatID, db.Summary{
			Outcome:         o.State,
			Reason:          o.Reason,
			InputTokens:     totals.InputTokens,
			OutputTokens:    totals.OutputTokens,
			CachedTokens:    totals.CachedTokens,
			ReasoningTokens: totals.ReasoningTokens,
			CostUSD:         totals.CostUSD,
		}))
		return o
	}

	emit(observability.SessionStartEvent(cfg.MuxonVersion, ws.Root()))
	_ = workspace.EnsureSessionBase(ws.Root(), sid)

	editFormat := cfg.EditFormat
	if editFormat == "" {
		editFormat = model.Capabilities.EditFormat
	}
	processes := impl.NewProcess()
	defer processes.StopAll()
	reg := tools.NewRegistry()
	reg.Register(impl.NewRead())
	reg.Register(impl.NewPatchFormat(editFormat))
	reg.Register(impl.NewFinish())
	if cfg.RegisterAllTools {
		reg.Register(impl.NewSearch())
		reg.Register(impl.NewWebSearch())
		reg.Register(impl.NewList())
		reg.Register(impl.NewWrite())
		reg.Register(impl.NewDelete())
		reg.Register(impl.NewRepoMap())
		reg.Register(impl.NewTodo())
		reg.Register(impl.NewAskUser())
		reg.Register(impl.NewGit())
		if eff.FilterCommand != "" {
			reg.Register(impl.NewTest())
		}
		if commandsOffered(cfg) {
			reg.Register(impl.NewShell())
			reg.Register(processes)
		}
		cp := NewCheckpointStore(ws.Root(), sid)
		reg.Register(impl.NewCheckpoint(cp.RestoreLatest))
	}
	for _, extra := range cfg.replaceTools {
		reg.Register(extra)
	}

	approvals := cfg.Approvals
	if approvals == nil {
		approvals = &tools.CommandApprovals{}
	}
	toolEnv := &tools.Env{
		Workspace:       ws,
		Trusted:         trusted,
		Session:         session,
		BenchmarkPolicy: cfg.BenchmarkPolicy,
		Headless:        !cfg.Interactive,
		AllowGitCommit:  eff.AllowCommit,
		FilterCommand:   eff.FilterCommand,
		AutoApprove:     cfg.Permission == permissionFull,
		Approvals:       approvals,
		ScrubKeys:       providerKeyNames(manifest),
		AskUser:         cfg.AskUser,
	}
	estimator := contextengine.NewEstimator()
	pol := security.NewPolicy()
	ign, _ := security.LoadIgnore(ws.Root(), pol)
	repoMap := contextengine.RepoMap(ws.Root(), cfg.Goal, ign, pol)
	cpStore := NewCheckpointStore(ws.Root(), sid)

	caps := ResolveCaps(cfg.Interactive, cfg.Caps, cfg.MaxRounds, uc)
	budget := NewBudget(caps)
	callSeq := 0
	newProvider := func(p provider.Provider, md *config.ModelDef, role string) provider.Provider {
		return &accountingProvider{
			base: p,
			accounting: &callAccounting{
				rates: router.RatesFromModel(md), served: servedRates(manifest, md.Provider), budget: &budget, totals: &totals,
				write: tw.Append, notify: notify,
			},
			identity: provider.CallIdentity{
				RequestID: sid, CellID: cfg.EvalCellID, Role: role,
			},
			sequence: &callSeq,
		}
	}
	activeProv = newProvider(activeProv, model, "worker")
	if routerProv != nil {
		if routerModel, err := manifest.ResolveRole("router"); err == nil {
			routerProv = newProvider(routerProv, routerModel, "router")
		}
	}
	class := router.ClassifyGoal(ctx, cfg.Goal, manifest, routerProv)
	emit(observability.GoalStartEvent(class.TaskType, class.Confidence))
	repair := RepairState{}
	loops := &loopDetector{}
	phase := tools.PhaseEditing

	verifyOpt := verifier.ResolveOptions{
		CLIOverride: cfg.VerifyCmd,
		ConfigCmd:   eff.VerifyCommand,
	}
	if verifyOpt.CLIOverride == "" {
		verifyOpt.CLIOverride = config.VerifyCommandFromEnv()
	}
	verifyArgv, verifyOK := verifier.Resolve(ws.Root(), verifyOpt)
	if len(cfg.VerifyArgv) > 0 {
		verifyArgv = append([]string(nil), cfg.VerifyArgv...)
		verifyOK = true
	}
	if !verifyOK && !cfg.Interactive {
		return finish(Outcome{State: StateFailed, Reason: "no_verify_command", ExitCode: 3}, "no verify command for workspace"), nil
	}

	records := newTestRecorder(workerBind, ws.Root(), sid, cfg.MuxonVersion, emit)
	var baseline verifier.BaselineCache
	baseline.StartBaseline(ctx, ws.Root(), verifyArgv, eff.Baseline)

	failedRevision, failedCommands := -1, 0
	firstTurn := true
	baselineNote := ""

	tryEscalate := func(in router.EscalationInput) bool {
		if cfg.DisableEscalation {
			return false
		}
		in.EscalationGeneration = session.EscalationsUsed
		in.MaxEscalations = caps.MaxEscalations
		in.EscalateAfterVerify = caps.EscalateAfterVerifyFails
		in.MaxToolRounds = caps.MaxToolRounds
		in.ToolRounds = session.ToolRounds
		in.VerifyPassed = session.EverVerifyPassed
		in.HasEscalatedRole = hasEscalatedRole && escalatedProv != nil
		in.RemainingCostUSD = budget.RemainingCostUSD()
		dec := router.ShouldEscalate(in)
		if !dec.Escalate {
			return false
		}
		if escalatedProv == nil || escalatedModel == nil {
			return false
		}
		if session.EscalationsUsed >= caps.MaxEscalations {
			return false
		}
		from := model.Model
		recordChatLog(database, chatID, "info", "escalated", "router", fmt.Sprintf("%s: %s -> %s", dec.Reason, from, escalatedModel.Model))
		emit(observability.EscalateEvent(from, escalatedModel.Model, dec.Reason, session.EscalationsUsed+1))
		emit(observability.StateTransitionEvent(state, StateEscalating, dec.Reason))
		session.EscalationsUsed++
		model = escalatedModel
		activeProv = newProvider(escalatedProv, escalatedModel, "escalated")
		emit(observability.StateTransitionEvent(StateEscalating, StateActing, "model_swapped"))
		return true
	}

	compactHistory := func(msgs []provider.Message, budget, window int) []provider.Message {
		if cfg.DisableCompaction {
			return msgs
		}
		next := contextengine.CompactHistory(msgs, budget, window, estimator)
		if historyChanged(msgs, next) {
			_ = tw.Append(observability.CompactEvent(estimator.EstimateMessages(msgs), estimator.EstimateMessages(next)))
			payload, err := json.Marshal(map[string]int{
				"tokens_before": estimator.EstimateMessages(msgs),
				"tokens_after":  estimator.EstimateMessages(next),
			})
			if err != nil {
				warnDB(err)
			} else {
				warnDB(database.RecordEvent(chatID, db.Event{Kind: "compact", Payload: payload}))
			}
		}
		return next
	}

	pauseForRoundLimit := func() (Outcome, error) {
		if err := ctx.Err(); err != nil && errors.Is(err, context.Canceled) {
			return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
		}
		msgs := append(append([]provider.Message(nil), history...), provider.Message{Role: "user", Content: toolRoundLimitSummary})
		if maxOutput := outputCap(caps, model); budget.FitsModelCall(estimator.EstimateMessages(msgs), maxOutput) {
			history = msgs
			appendMsg(history[len(history)-1])
			resp, err := activeProv.Complete(ctx, provider.Request{
				ModelID:         model.Model,
				Messages:        history,
				MaxOutputTokens: maxOutput,
			})
			if err != nil {
				if errors.Is(err, context.Canceled) {
					return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
				}
				recordChatLog(database, chatID, "warn", "summary call failed", "provider", err.Error())
			} else {
				if text := visibleAssistantText(resp.Text); text != "" {
					if cfg.OnAssistant != nil {
						cfg.OnAssistant(text)
					}
					msg := provider.Message{Role: "assistant", Content: text}
					history = append(history, msg)
					appendMsg(msg)
				}
			}
		}
		emit(observability.StateTransitionEvent(state, StatePaused, "tool_rounds_exhausted"))
		return finish(Outcome{State: StatePaused, Reason: "tool_rounds_exhausted", ExitCode: 0}, fmt.Sprintf("rounds %d max %d", session.ToolRounds, caps.MaxToolRounds)), nil
	}

	for round := 0; (round < caps.MaxToolRounds || state == StateVerifying) && state != StateDone && state != StateFailed && state != StateCancelled; round++ {
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.Canceled) {
				return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
			}
			return finish(Outcome{State: StateFailed, Reason: "setup", ExitCode: 1}, err.Error()), err
		}
		switch state {
		case StateActing:
			if cfg.ForceEscalate {
				tryEscalate(router.EscalationInput{ForceUser: true})
				cfg.ForceEscalate = false
			}
			if class.LowConfidence() {
				tryEscalate(router.EscalationInput{LowRouterConfidence: true})
			}
			if session.ToolRounds >= (caps.MaxToolRounds*60)/100 && !session.EverVerifyPassed {
				tryEscalate(router.EscalationInput{})
			}
			if firstTurn {
				baselineNote = baseline.Note()
				firstTurn = false
			}
			window := model.Capabilities.ContextWindow
			history = compactHistory(history, contextengine.TurnInputBudget(window), window)
			turn := contextengine.BuildTurn(contextengine.TurnInput{
				Goal:              cfg.Goal,
				History:           history,
				ToolProtocol:      model.Capabilities.ToolProtocol,
				PromptVariant:     model.Capabilities.PromptVariant,
				ToolSpecs:         reg.Specs(),
				WorkspaceRoot:     ws.Root(),
				RepoMap:           repoMap,
				Trusted:           trusted,
				Phase:             phase,
				ContextWindow:     model.Capabilities.ContextWindow,
				Estimator:         estimator,
				ToolRounds:        session.ToolRounds,
				MaxToolRounds:     caps.MaxToolRounds,
				Parallel:          model.Capabilities.ParallelToolCalls,
				DisableCompaction: cfg.DisableCompaction,
			})
			if baselineNote != "" {
				turn.Messages[len(turn.Messages)-1].Content = baselineNote + turn.Messages[len(turn.Messages)-1].Content
				baselineNote = ""
			}
			maxOutput := outputCap(caps, model)
			if !budget.FitsModelCall(turn.EstimatedInputTokens, maxOutput) {
				if !budget.Compacted {
					history = compactHistory(history, turn.EstimatedInputTokens/2, model.Capabilities.ContextWindow)
					budget.Compacted = true
					continue
				}
				return finish(Outcome{State: StateFailed, Reason: "budget_exhausted", ExitCode: 1}, fmt.Sprintf("token budget: estimated input %d + max output %d exceeds remaining %d", turn.EstimatedInputTokens, maxOutput, budget.Remaining)), nil
			}
			rates := router.RatesFromModel(model)
			if caps.CostBudgetUSD > 0 && !rates.CanEnforce() {
				return finish(Outcome{State: StateFailed, Reason: "budget_exhausted", ExitCode: 1}, "cost_unknown: no price basis for paid model call"), nil
			}
			estUSD := (float64(turn.EstimatedInputTokens)*rates.InputPerM + float64(maxOutput)*rates.OutputPerM) / 1e6
			if !budget.FitsCost(estUSD) {
				return finish(Outcome{State: StateFailed, Reason: "budget_exhausted", ExitCode: 1}, fmt.Sprintf("cost budget: estimated %.4f + spent %.4f exceeds cap %.4f", estUSD, budget.CostSpentUSD, caps.CostBudgetUSD)), nil
			}
			req := provider.Request{
				ModelID:         model.Model,
				Messages:        turn.Messages,
				Tools:           turn.Tools,
				MaxOutputTokens: maxOutput,
			}
			started := time.Now()
			structuredOutput := cfg.StructuredOutput
			if structuredOutput == "" {
				structuredOutput = model.Capabilities.StructuredOut
			}
			out, resp, err := toolcall.Next(ctx, activeProv, req, toolcall.DispatchInput{
				ToolProtocol:     model.Capabilities.ToolProtocol,
				Phase:            phase,
				Specs:            reg.Specs(),
				StructuredOutput: structuredOutput,
				DisableSalvage:   cfg.DisableSalvage,
			})
			callCost, _ := router.CostUSD(rates, resp.Usage)
			if id, werr := database.RecordTurn(chatID, db.Turn{
				Request:              storedRequest(turn),
				Response:             storedResponse(resp, err),
				InputTokens:          resp.Usage.InputTokens,
				OutputTokens:         resp.Usage.OutputTokens,
				CachedTokens:         resp.Usage.CachedTokens,
				ReasoningTokens:      resp.Usage.ReasoningTokens,
				CostUSD:              callCost,
				Latency:              time.Since(started),
				PrefixHash:           turn.PrefixHash,
				EstimatedInputTokens: turn.EstimatedInputTokens,
			}); werr != nil {
				warnDB(werr)
			} else {
				lastTurnID = id
			}
			if err != nil && cfg.Interactive && errors.Is(err, toolcall.ErrNoToolCalls) {
				if text := visibleAssistantText(out.Text); text != "" {
					if cfg.OnAssistant != nil {
						cfg.OnAssistant(text)
					}
					msg := provider.Message{Role: "assistant", Content: text}
					history = append(history, msg)
					appendMsg(msg)
					if ws.Revision() == failedRevision && session.CommandsRun == failedCommands {
						return finish(Outcome{State: StateFailed, Reason: "verify_failed", ExitCode: 1}, "the model stopped without fixing the failed check"), nil
					}
					if ws.Changed() {
						emit(observability.StateTransitionEvent(state, StateVerifying, "answered"))
						state = StateVerifying
						continue
					}
					emit(observability.StateTransitionEvent(state, StateDone, "answered"))
					return finish(Outcome{State: StateDone, Reason: "answered", ExitCode: 0}, ""), nil
				}
			}
			if err != nil && !repairableToolErr(err) {
				return finish(Outcome{State: StateFailed, Reason: "model_error", ExitCode: 1}, toolFailureText(err, resp)), err
			}
			if err != nil {
				malformed++
				detail := toolFailureText(err, resp)
				if repair.ConsecutiveFailure(err) {
					if tryEscalate(router.EscalationInput{ConsecutiveMalformed: true}) {
						recordChatLog(database, chatID, "error", "tool call parse failed", "toolcall", detail)
						repair = RepairState{}
						continue
					}
					return finish(Outcome{State: StateFailed, Reason: "tool_parse_exhausted", ExitCode: 1}, detail), err
				}
				if repair.ShouldRepair(err) {
					recordChatLog(database, chatID, "warn", "tool call parse failed", "toolcall", detail)
					msg := repair.RepairMessage(model.Capabilities.ParallelToolCalls)
					history = append(history, msg)
					appendMsg(msg)
					continue
				}
				return finish(Outcome{State: StateFailed, Reason: "no_tool_call", ExitCode: 1}, detail), err
			}
			repair = RepairState{}
			text := visibleAssistantText(out.Text)
			if text != "" && cfg.OnAssistant != nil {
				cfg.OnAssistant(text)
			}
			estimator.ObserveUsage(resp.Usage.InputTokens, turn.EstimatedInputTokens)
			if openai.TruncatedByServer(turn.EstimatedInputTokens, resp.Usage.InputTokens) {
				emit(observability.TruncatedByServerEvent())
			}
			if nudge, pattern, fire := loops.Check(); fire && !cfg.DisableLoopDetection {
				loopsDetected++
				recordChatLog(database, chatID, "warn", "loop detected", "loop", pattern)
				emit(observability.Event{Type: "loop.detected", Reason: pattern})
				if loops.ShouldEscalate() {
					if tryEscalate(router.EscalationInput{LoopSecondFire: true}) {
						continue
					}
					return finish(Outcome{State: StateFailed, Reason: "loop_detected", ExitCode: 1}, pattern), nil
				}
				msg := provider.Message{Role: "user", Content: nudge}
				history = append(history, msg)
				appendMsg(msg)
			}
			history = contextengine.AppendAssistantToolCalls(history, out.Calls)
			if text != "" && len(history) > 0 {
				history[len(history)-1].Content = text
			}
			if n := len(history); n > 0 && len(resp.Replay) > 0 {
				history[n-1].Replay = resp.Replay
			}
			if n := len(history); n > 0 {
				appendMsg(history[n-1])
			}
			emit(observability.StateTransitionEvent(state, StateTooling, ""))
			state = StateTooling
			session.ToolRounds++

			noteCall := func(call provider.ToolCall) {
				ev := observability.ToolCallEvent(call.Name, session.ToolRounds)
				ev.Salvaged = out.Salvaged
				if cfg.TraceToolDetails {
					ev.Arguments = traceText(string(call.Arguments))
				}
				emit(ev)
			}
			noteTool := func(call provider.ToolCall, res tools.Result, took time.Duration) {
				loops.RecordResult(call, res.OK)
				ev := observability.ToolResultEvent(call.Name, session.ToolRounds, res.OK, res.ApplyStrategy, took.Milliseconds())
				if cfg.TraceToolDetails {
					ev.Output = traceText(res.Text)
				}
				emit(ev)
				if cfg.OnTool != nil {
					cfg.OnTool(ToolActivity{Name: call.Name, Args: call.Arguments, Done: true, OK: res.OK, Output: res.Text})
				}
				history = contextengine.AppendToolResult(history, call.ID, call.Name, res.Text)
				appendMsg(provider.Message{Role: "tool", Content: res.Text, ToolCallID: call.ID, Name: call.Name})
				errText := ""
				if !res.OK {
					errText = res.Text
					recordChatLog(database, chatID, "error", "tool call failed", call.Name, res.Text)
				}
				warnDB(database.RecordTool(chatID, db.ToolCall{
					TurnID:    lastTurnID,
					Name:      call.Name,
					Phase:     phase,
					Arguments: storableArgs(call.Arguments),
					Result:    res.Text,
					OK:        res.OK,
					Error:     errText,
				}))
			}
			rejectCall := func(call provider.ToolCall, msg string) {
				if cfg.OnTool != nil {
					cfg.OnTool(ToolActivity{Name: call.Name, Args: call.Arguments})
				}
				noteTool(call, tools.Fail(toolEnv, call.Name, msg), 0)
				emit(observability.StateTransitionEvent(state, StateActing, ""))
				state = StateActing
			}

			for i, call := range out.Calls {
				noteCall(call)
				if i >= toolcall.MaxBatchCalls {
					rejectCall(call, fmt.Sprintf("not run: at most %d tool calls run per turn", toolcall.MaxBatchCalls))
					continue
				}
				loops.RecordToolCall(call.Name, call.Arguments, ws.Revision())
				if err := reg.Check(call.Name, phase); err != nil {
					rejectCall(call, err.Error())
					continue
				}
				tool, err := reg.Get(call.Name)
				if err != nil {
					rejectCall(call, err.Error())
					continue
				}
				if cfg.OnTool != nil {
					cfg.OnTool(ToolActivity{Name: call.Name, Args: call.Arguments})
				}
				toolStarted := time.Now()
				res, err := tool.Run(ctx, toolEnv, call.Arguments)
				took := time.Since(toolStarted)
				if err != nil {
					noteTool(call, tools.Fail(toolEnv, call.Name, err.Error()), took)
					for _, later := range out.Calls[i+1:] {
						noteCall(later)
						if cfg.OnTool != nil {
							cfg.OnTool(ToolActivity{Name: later.Name, Args: later.Arguments})
						}
						noteTool(later, tools.Fail(toolEnv, later.Name, "not run"), 0)
					}
					return finish(Outcome{State: StateFailed, Reason: "tool_error", ExitCode: 1}, err.Error()), err
				}
				noteTool(call, res, took)
				if call.Name == "patch" && res.OK {
					var pa struct {
						Path string `json:"path"`
					}
					_ = json.Unmarshal(call.Arguments, &pa)
					if pa.Path != "" {
						_ = cpStore.Save(pa.Path)
					}
				}
				if call.Name == "finish" && res.OK && session.FinishSummary != "" && cfg.OnAssistant != nil {
					cfg.OnAssistant(session.FinishSummary)
				}
				if call.Name == "finish" && res.OK {
					if session.PendingVerify {
						emit(observability.StateTransitionEvent(state, StateVerifying, "finish"))
						state = StateVerifying
					} else {
						emit(observability.StateTransitionEvent(state, StateDone, "finish"))
						state = StateDone
					}
					for _, later := range out.Calls[i+1:] {
						noteCall(later)
						if cfg.OnTool != nil {
							cfg.OnTool(ToolActivity{Name: later.Name, Args: later.Arguments})
						}
						noteTool(later, tools.Fail(toolEnv, later.Name, "not run: finish was called earlier in this batch"), 0)
					}
					break
				}
				emit(observability.StateTransitionEvent(state, StateActing, ""))
				state = StateActing
			}

		case StateVerifying:
			processes.StopAll()
			if !verifyOK {
				verifyArgv, verifyOK = verifier.Resolve(ws.Root(), verifyOpt)
			}
			if !verifyOK {
				if cfg.AskUser == nil {
					return finish(Outcome{State: StateFailed, Reason: "no_verify_command", ExitCode: 3}, "no verify command for workspace"), nil
				}
				command, err := askVerifyCommand(ctx, cfg.AskUser)
				if err != nil {
					if ctx.Err() != nil {
						return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
					}
					return finish(Outcome{State: StateFailed, Reason: "no_verify_command", ExitCode: 3}, err.Error()), err
				}
				if command == "" {
					emit(observability.StateTransitionEvent(state, StateDone, "unverified"))
					return finish(Outcome{State: StateDone, Reason: "unverified", ExitCode: 0}, ""), nil
				}
				userVerifyCommand = command
				verifyArgv, verifyOK = verifier.Resolve(ws.Root(), verifier.ResolveOptions{CLIOverride: command})
			}
			session.VerifyAttempts++
			if session.VerifyAttempts > caps.MaxVerifyAttempts {
				return finish(Outcome{State: StateFailed, Reason: "verify_exhausted", ExitCode: 1}, fmt.Sprintf("attempts %d max %d", session.VerifyAttempts, caps.MaxVerifyAttempts)), nil
			}
			tested, started := records.identify(ctx), time.Now()
			vres, err := verifier.Run(ctx, ws.Root(), verifyArgv)
			if err != nil {
				return finish(Outcome{State: StateFailed, Reason: "verify_error", ExitCode: 1}, err.Error()), err
			}
			verifyEvent := observability.VerifyRunEvent(vres.Command, vres.ExitCode, vres.Passed, vres.DurationMS)
			if cfg.TraceToolDetails {
				verifyEvent.Output = traceText(vres.Excerpt)
			}
			emit(verifyEvent)
			records.send(ctx, tested, started, vres)
			if vres.Passed && startupWanted(cfg, eff.Startup, verifyOpt, userVerifyCommand) {
				check, ran, err := checkStartup(ctx, ws.Root(), toolEnv.ScrubKeys, cfg.TraceToolDetails, emit)
				if err != nil {
					return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
				}
				if ran {
					vres = check
				}
			}
			if vres.Passed {
				session.PendingVerify = false
				session.ConsecutiveVerifyFails = 0
				session.EverVerifyPassed = true
				emit(observability.StateTransitionEvent(state, StateDone, "verified"))
				state = StateDone
			} else {
				session.ConsecutiveVerifyFails++
				failedRevision, failedCommands = ws.Revision(), session.CommandsRun
				bundle := verifier.ParseGoTest(vres.Excerpt)
				failure := verifier.FormatVerifyFailure(vres, bundle)
				recordChatLog(database, chatID, "warn", "verify failed", "verify", fmt.Sprintf("exit %d\n%s", vres.ExitCode, failure))
				if !cfg.DisableVerificationFeedback {
					history = appendVerifyFailure(history, failure)
					appendMsg(history[len(history)-1])
				}
				if tryEscalate(router.EscalationInput{ConsecutiveVerifyFails: session.ConsecutiveVerifyFails}) {
					state = StateActing
					continue
				}
				emit(observability.StateTransitionEvent(state, StateActing, "verify_fail"))
				state = StateActing
			}

		default:
			return finish(Outcome{State: StateFailed, Reason: "bad_state", ExitCode: 1}, state), nil
		}
	}
	if state == StateDone {
		reason := "no_changes"
		if session.EverVerifyPassed {
			reason = "verified"
		}
		return finish(Outcome{State: StateDone, Reason: reason, ExitCode: 0}, ""), nil
	}
	if !cfg.Interactive {
		return finish(Outcome{State: StateFailed, Reason: "tool_rounds_exhausted", ExitCode: 1}, fmt.Sprintf("rounds %d max %d", session.ToolRounds, caps.MaxToolRounds)), nil
	}
	return pauseForRoundLimit()
}

func openHistory(path string) (*db.DB, error) {
	if path == "" {
		return db.Open()
	}
	return db.OpenAt(path)
}

const toolRoundLimitSummary = "Tool round limit reached. Briefly summarize what you changed, what is left, and the next step."

// M0ScriptedResponses builds the default fixture-fix script.
func M0ScriptedResponses() []provider.Response {
	readArgs, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "start_line": 1, "end_line": 10,
	})
	patchArgs, _ := json.Marshal(map[string]interface{}{
		"path": "sum.go", "format": "search_replace",
		"replacements": []map[string]string{
			{"search": "return a - b", "replace": "return a + b"},
		},
	})
	finishArgs, _ := json.Marshal(map[string]string{"summary": "fixed sum"})
	return []provider.Response{
		{ToolCalls: []provider.ToolCall{{ID: "1", Name: "read", Arguments: readArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "2", Name: "patch", Arguments: patchArgs}}, FinishReason: "tool_calls"},
		{ToolCalls: []provider.ToolCall{{ID: "3", Name: "finish", Arguments: finishArgs}}, FinishReason: "tool_calls"},
	}
}

func visibleAssistantText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
		return ""
	}
	return text
}
