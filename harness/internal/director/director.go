package director

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/index"
	"github.com/angelrdavila/muxon/harness/internal/observability"
	"github.com/angelrdavila/muxon/harness/internal/process"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/openai"
	"github.com/angelrdavila/muxon/harness/internal/router"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/security"
	sessionstore "github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/toolcall"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/impl"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

const defaultSessionID = "test-session"

// Outcome is the terminal session result.
type Outcome struct {
	State    string
	Reason   string
	ExitCode int
	History  []provider.Message
	// Shortened is what compaction took out of History. Pass both to the next goal.
	Shortened             contextengine.Shortened
	ProtectedFilesChanged []string
	CandidateTestFiles    []string
	// VerifyCommand is the command the user supplied when none was detected.
	VerifyCommand string
	// AffectedCommand is the command for affected tests that the user approved, and
	// AffectedDeclined reports that the user does not want one.
	AffectedCommand  string
	AffectedDeclined bool
	// Unchecked says what the check of the goal left out.
	Unchecked string
	// ChatID is where the conversation is stored. See [Config.ChatID].
	ChatID string
	// Skills are the names of the skills that were loaded at the end.
	Skills []string
	// Changed reports whether the goal changed files that the project's check may cover,
	// which mock-ups are not.
	Changed bool
	// Limit names the budget that a goal ran out of, and the setting for it.
	Limit string
}

// Caveat tells the user what the reason of an outcome leaves out: what a goal that ended
// as done did not prove, or which budget ran out.
func (o Outcome) Caveat() string {
	switch {
	case o.Unchecked != "":
		return o.Unchecked
	case o.Reason == ReasonPreexistingFailures:
		return PreexistingFailuresDetail
	case o.Reason == ReasonAffectedPassed:
		return AffectedPassedDetail
	}
	return o.Limit
}

// Config drives a director run.
type Config struct {
	Goal      string
	Workspace string
	Trusted   bool
	// NoProject is set when Workspace is a folder that muxon made for a chat without a project.
	// Then only the model writes there, so nothing in it counts as settings, instructions or
	// skills. The model gets no repo map and no git tool, and its changes are only checked with
	// VerifyCmd.
	NoProject bool
	// Pictures belong to the goal, and [sessionstore.SavePicture] saved them. Evals and
	// muxon run have none.
	Pictures     []provider.Image
	MuxonVersion string
	Provider     provider.Provider
	Manifest     *config.Manifest
	MaxRounds    int
	TracePath    string
	// DatabasePath keeps this session's history in its own file instead of the
	// machine's database.
	DatabasePath string
	SessionID    string
	Caps         SessionCaps
	VerifyCmd    string
	// VerifyArgv is a check that nothing else may replace. Evals set it.
	VerifyArgv []string
	// AffectedCommand and AffectedDeclined carry the user's answer from one goal to the
	// next. See [Outcome.AffectedCommand].
	AffectedCommand     string
	AffectedDeclined    bool
	RegisterAllTools    bool
	WorkerModelOverride string
	EvalCellID          string
	BenchmarkPolicy     *tools.BenchmarkPolicy
	NoPlan              bool
	// Skills are the names of skills that are loaded when the goal starts. The goal
	// fails if one can't be loaded, also because RegisterAllTools is off.
	Skills []string
	// DisableSkills runs the goal as if there were no skills. Evals set it, because
	// skills change the prompt.
	DisableSkills bool
	// ShowPreview shows a file of the workspace to the user, and returns its address. Leave it
	// nil when no user is present.
	ShowPreview func(ctx context.Context, path string) (url string, err error)
	// KeepShown stores a file as a document of the project before it is shown, also when no
	// user is present. Nil means that it is not stored.
	KeepShown func(ctx context.Context, path string) error
	// DisablePreview leaves out the tools that show and export a file. Evals set it, because
	// each tool changes the prompt.
	DisablePreview bool
	// Mockup is the mock-up that the user is looking at, relative to the workspace. The
	// model then knows what a goal such as "make it bigger" is about.
	Mockup string
	// Permission is the tier: read-only, edit or full. Empty means edit.
	Permission string
	// AutoApprove lets a headless session use the commands and sites of the full tier.
	AutoApprove bool
	// Approvals carries what the user approved from one goal to the next. When set,
	// its auto mode decides whether commands run and sites open without asking, not
	// Permission, so that the user can change it while the goal runs.
	Approvals   *tools.Approvals
	OnEvent     func(observability.Event)
	OnAssistant func(text string)
	// OnDelta receives a reply while the model writes it. The last piece of each
	// reply has Reset set, and OnAssistant with the complete text may follow.
	OnDelta func(provider.Delta)
	OnTool  func(ToolActivity)
	// OnCheckStart receives the command of a check of the work before it runs. OnCheck
	// follows, unless the check could not run or the goal was cancelled.
	OnCheckStart func(command []string)
	// OnCheck receives each check of the work with its output, which the trace and
	// OnEvent leave out.
	OnCheck func(verifier.Result)
	// OnWebContent is called once, when content from the web has entered the goal.
	// Commands and new sites then need approval until the goal ends, also in auto mode.
	// Evals and muxon run leave it nil, because no user is present.
	OnWebContent func()
	// Processes holds what runs in the background, which goes on after the goal. Nil
	// ends the processes of the goal with it.
	Processes *process.Set
	// Browser shows the pages that the model opens, which stay after the goal. Nil ends
	// the browser of the goal with it.
	Browser *browser.Browser
	// Vision carries which models see pictures from one goal to the next. Nil means that
	// nothing is known yet.
	Vision *Vision
	// Windows carries the context windows that servers stated from one goal to the next.
	// Nil means that nothing is known yet.
	Windows *Windows
	// Protocols carries which models take tools natively from one goal to the next. Nil means
	// that nothing is known yet.
	Protocols *Protocols
	// AskUser, AskCommand and AskSite block until the user answers. Leave them nil
	// when no user is present.
	AskUser    func(ctx context.Context, question string, choices []string) (string, error)
	AskCommand func(context.Context, tools.CommandRequest) (tools.Answer, error)
	AskSite    func(context.Context, tools.SiteRequest) (tools.Answer, error)
	// TakeTurn makes a command that may run long wait for those of other sessions. Nil means
	// that commands never wait. Evals leave it nil, because waiting would count as their time.
	TakeTurn      tools.TakeTurn
	ForceEscalate bool
	// TraceToolDetails adds tool arguments, tool output and the reason text of
	// the last step to the local trace, redacted and clipped. Leave it off for
	// user sessions, so that workspace content stays out of ZDR traces.
	TraceToolDetails bool
	Interactive      bool
	History          []provider.Message
	// Shortened is what compaction took out of History in earlier goals. See
	// [Outcome.Shortened]. A model with a larger context window gets it back.
	Shortened contextengine.Shortened
	// ChatID says where History is stored, if it is. The goal then ends with
	// [ErrDeleted] when the user has deleted the session, because the rest of the
	// conversation would be saved without its start.
	ChatID string
	// Ablation controls. Zero values keep the production defaults.
	EditFormat       string
	StructuredOutput string
	DisableSalvage   bool
	// DisableToolTrial keeps a model without a profile on the assumed tool protocol.
	DisableToolTrial            bool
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
	// ID tells the calls of a goal apart, also when the model repeats or omits its
	// own IDs.
	ID     string
	Name   string
	Args   json.RawMessage
	Done   bool
	OK     bool
	Output string
	// Images are pictures that the tool took. Unseen is set when the model can't see them.
	Images []provider.Image
	Unseen bool
}

// Run executes the session state machine. A goal that the user cancels ends as
// cancelled, without an error, whatever it was doing.
func Run(ctx context.Context, cfg Config) (Outcome, error) {
	out, err := run(ctx, withMasks(cfg))
	if out.State == StateCancelled {
		return out, nil
	}
	if err != nil {
		err = maskedError{err}
	}
	return out, err
}

func run(ctx context.Context, cfg Config) (Outcome, error) {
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
	eb, noEscalation := router.ResolveEscalated(manifest, workerBind)
	if noEscalation == nil {
		escalatedModel = eb.Model
		escalatedProv = activeProv
		if eb.ProviderName != workerBind.ProviderName {
			escalatedProv, noEscalation = router.NewProvider(eb)
		}
		hasEscalatedRole = noEscalation == nil
	}
	var routerProv provider.Provider
	if rb, err := router.ResolveRole(manifest, "router"); err == nil && allowed(rb) {
		routerProv, _ = router.NewProvider(rb)
	}

	eff := effectiveConfig(cfg, ws.Root())
	uc, _ := config.LoadUserConfig()
	sid := cfg.SessionID
	if sid == "" {
		sid = defaultSessionID
	}
	secrets, secretsErr := secret.Load()
	commandSecrets, siteSecrets := usableSecrets(cfg, secrets)
	database, err := openHistory(cfg.DatabasePath, ws.Root())
	if err != nil {
		return Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err
	}
	defer database.Close()
	chatID := cfg.ChatID
	defer func() { removeDeleted(ctx, database, chatID, ws.Root(), sid) }()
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

	started, err := database.StartChat(db.Chat{
		ID: cfg.ChatID, SessionID: sid, Workspace: ws.Root(), Model: model.Model, Provider: model.Provider,
	})
	if errors.Is(err, db.ErrNoSession) {
		return deletedOutcome, ErrDeleted
	}
	warnDB(err)
	if err == nil {
		chatID = started
	}

	session := &tools.SessionState{OnTaint: cfg.OnWebContent}
	var totals observability.UsageTotals
	var malformed int
	var loopsDetected int
	history := append([]provider.Message(nil), cfg.History...)
	for i := range history {
		history[i].Goal = false
	}
	shortened := cfg.Shortened.Past()
	if goal := strings.TrimSpace(cfg.Goal); goal != "" || len(cfg.Pictures) > 0 {
		msg := provider.Message{Role: "user", Content: goal, Images: cfg.Pictures, Goal: true}
		history = append(history, msg)
		warnDB(database.AppendMessages(chatID, []db.Message{storedMessage(msg)}))
	}
	var lastTurnID int64
	var userVerifyCommand string
	userAffected, affectedDeclined := cfg.AffectedCommand, cfg.AffectedDeclined
	appendMsg := func(msg provider.Message) {
		stored := storedMessage(msg)
		if msg.Role == "user" {
			stored.Name = harnessName
		}
		warnDB(database.AppendMessages(chatID, []db.Message{stored}))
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
	goalSkills := skills.NewSet(nil, nil)
	finish := func(o Outcome, detail string) Outcome {
		if o.State == StateFailed && errors.Is(ctx.Err(), context.Canceled) {
			o = Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}
		}
		if o.State != StateDone {
			level := "error"
			if o.State == StateCancelled || o.State == StatePaused {
				level = "warn"
			}
			recordChatLog(database, chatID, level, o.Reason, "session", detail)
		}
		o.History, o.Shortened = append([]provider.Message(nil), history...), shortened
		o.VerifyCommand = userVerifyCommand
		o.AffectedCommand, o.AffectedDeclined = userAffected, affectedDeclined
		o.ChatID = chatID
		o.Changed = ws.Changed()
		for _, skill := range goalSkills.Loaded() {
			o.Skills = append(o.Skills, skill.Name)
		}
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
	if secretsErr != nil {
		recordChatLog(database, chatID, "warn", "secrets can't be used or hidden", "secrets", secretsErr.Error())
		emit(observability.SecretsSkippedEvent(secretsErr))
	}
	checkpoints := checkpoint.New(ws.Root(), sid)
	if err := checkpoints.Start(ctx); err != nil {
		recordChatLog(database, chatID, "warn", "could not save the project at the start of the session", "checkpoint", err.Error())
	}

	var library []skills.Skill
	if cfg.RegisterAllTools && !cfg.DisableSkills {
		var problems []error
		library, problems = skills.Load(ws.Root(), trusted && !cfg.NoProject)
		for _, problem := range problems {
			recordChatLog(database, chatID, "warn", "skill left out", "skills", problem.Error())
			emit(observability.SkillSkippedEvent(problem))
		}
	}

	editFormat := cfg.EditFormat
	if editFormat == "" {
		editFormat = model.Capabilities.EditFormat
	}
	background := cfg.Processes
	if background == nil {
		background = process.NewSet()
		defer background.Close()
	}
	processes := impl.NewProcess(background, cfg.Processes != nil, commandSecrets...)
	browserOptions := func() (browser.Options, error) { return BrowserOptions(ws.Root()) }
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
		if !cfg.NoProject {
			reg.Register(impl.NewRepoMap())
		}
		reg.Register(impl.NewTodo())
		reg.Register(impl.NewAskUser())
		if !cfg.NoProject {
			reg.Register(impl.NewGit(commandsOffered(cfg)))
		}
		if eff.FilterCommand != "" {
			reg.Register(impl.NewTest())
		}
		if commandsOffered(cfg) {
			reg.Register(impl.NewShell(commandSecrets...))
			reg.Register(processes)
		}
		if sitesOffered(cfg) {
			reg.Register(impl.NewFetch())
			web := cfg.Browser
			if web == nil {
				web = browser.New(browser.Options{})
				defer closeBrowser(web)
			}
			reg.Register(impl.NewBrowser(web, browserOptions, siteSecrets...))
		}
		reg.Register(impl.NewCheckpoint())
		if !cfg.DisablePreview {
			reg.Register(impl.NewPreview(browserOptions))
			reg.Register(impl.NewExport(browserOptions))
		}
	}
	if len(library) > 0 {
		reg.Register(impl.NewSkill())
	}
	for _, extra := range cfg.replaceTools {
		reg.Register(extra)
	}

	approvals := cfg.Approvals
	if approvals == nil {
		approvals = tools.NewApprovals(false)
	}
	toolEnv := &tools.Env{
		Workspace:       ws,
		Trusted:         trusted,
		Session:         session,
		BenchmarkPolicy: cfg.BenchmarkPolicy,
		Headless:        !cfg.Interactive,
		AllowGitCommit:  eff.AllowCommit,
		FilterCommand:   eff.FilterCommand,
		TestPaths:       verifier.NewTestPaths(eff.TestFiles),
		AutoApprove:     cfg.Approvals == nil && cfg.Permission == permissionFull,
		Approvals:       approvals,
		UseSecrets:      cfg.Interactive,
		ScrubKeys:       providerKeyNames(manifest),
		AskUser:         cfg.AskUser,
		AskCommand:      cfg.AskCommand,
		AskSite:         cfg.AskSite,
		ShowPreview:     cfg.ShowPreview,
		KeepShown:       cfg.KeepShown,
		TakeTurn:        cfg.TakeTurn,
		Checkpoints:     checkpoints,
		SavePicture:     func(png []byte) (string, error) { return sessionstore.SavePicture(ws.Root(), sid, png) },
		CommandTimeout:  eff.VerifyTimeout,
	}
	if cfg.NoProject {
		toolEnv.CommandEnv = []string{"GIT_CEILING_DIRECTORIES=" + filepath.Dir(ws.Root())}
	}
	estimator := contextengine.NewEstimator()
	pol := security.NewPolicy()
	ign, _ := security.LoadIgnore(ws.Root(), pol)
	var repoMap *index.Map
	designFile := ""
	if !cfg.NoProject {
		repoMap = contextengine.RepoMap(ws.Root(), cfg.Goal, ign, pol)
		design, err := contextengine.FindDesign(ws.Root(), trusted)
		if err != nil {
			recordChatLog(database, chatID, "warn", "design file left out", "design", err.Error())
			emit(observability.DesignSkippedEvent(err))
		}
		if design.Exists {
			designFile = design.Path
		}
	}

	caps := ResolveCaps(cfg.Interactive, cfg.Caps, cfg.MaxRounds, uc)
	if cfg.ForceEscalate {
		caps.MaxEscalations = max(1, caps.MaxEscalations)
	}
	budget := NewBudget(caps)
	callSeq := 0
	// servedWindow and outputFloor adjust the model's profile to what its server
	// turned out to accept. Zero means no adjustment, and a negative outputFloor that
	// the server refused a higher limit.
	servedWindow, outputFloor := 0, 0
	var sentParts observability.ContextParts
	windows := cfg.Windows
	if windows == nil {
		windows = NewWindows()
	}
	model = windows.apply(ctx, model, activeProv)
	contextWindow := func() int {
		window := model.Capabilities.ContextWindow
		if servedWindow > 0 && (window <= 0 || servedWindow < window) {
			return servedWindow
		}
		return window
	}
	vision := cfg.Vision
	if vision == nil {
		vision = NewVision()
	}
	protocols := cfg.Protocols
	if protocols == nil {
		protocols = NewProtocols()
	}
	goalSkills = skills.NewSet(library, func() int { return contextengine.SkillRoom(contextWindow()) })
	for _, name := range cfg.Skills {
		if _, err := goalSkills.Load(name); err != nil {
			return finish(Outcome{State: StateFailed, Reason: "setup", ExitCode: 3}, err.Error()), err
		}
	}
	toolEnv.Skills = goalSkills
	newProvider := func(p provider.Provider, md *config.ModelDef, role string, window func() int) provider.Provider {
		accounted := &accountingProvider{
			base: p,
			accounting: &callAccounting{
				rates: router.RatesFromModel(md), served: servedRates(manifest, md.Provider), budget: &budget, totals: &totals,
				window: window, parts: func() observability.ContextParts { return sentParts }, write: tw.Append, notify: notify,
			},
			identity: provider.CallIdentity{
				RequestID: sid, CellID: cfg.EvalCellID, Role: role,
			},
			sequence: &callSeq,
		}
		return maskingProvider{&pictureProvider{base: accounted, workspace: ws.Root(), vision: vision, model: md, failed: func(err error, refused bool) {
			if !refused {
				recordChatLog(database, chatID, "warn", "a request only worked without its pictures", "provider", err.Error())
				return
			}
			vision.refuse(md)
			recordChatLog(database, chatID, "warn", "the server refused a picture", "provider", err.Error())
			emit(observability.VisionRefusedEvent(md.Model))
		}}}
	}
	reachable := activeProv
	seesPictures := func() bool { return vision.of(ctx, model, reachable) }
	if len(cfg.Pictures) > 0 && !seesPictures() {
		emit(observability.VisionOffEvent(model.Model))
	}
	activeProv = newProvider(activeProv, model, "worker", contextWindow)
	if routerProv != nil {
		if routerModel, err := manifest.ResolveRole("router"); err == nil {
			routerProv = newProvider(routerProv, routerModel, "router", nil)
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
	if verifyOpt.CLIOverride == "" && !cfg.NoProject {
		verifyOpt.CLIOverride = config.VerifyCommandFromEnv()
	}
	var verifyArgv []string
	verifyOK := false
	if !cfg.NoProject || verifyOpt.CLIOverride != "" {
		verifyArgv, verifyOK = verifier.Resolve(ws.Root(), verifyOpt)
	}
	if len(cfg.VerifyArgv) > 0 {
		verifyArgv = append([]string(nil), cfg.VerifyArgv...)
		verifyOK = true
	}
	records := newTestRecorder(workerBind, ws.Root(), sid, cfg.MuxonVersion, emit)

	plan := checkPlan{
		ws: ws, env: toolEnv, root: ws.Root(), testPaths: toolEnv.TestPaths,
		limit: cmp.Or(eff.VerifyTimeout, verifier.DefaultTimeout), strict: len(cfg.VerifyArgv) > 0,
		full: verifyArgv, affected: cfg.AffectedCommand,
		mayApprove: cfg.Interactive && cfg.AskCommand != nil,
	}
	if plan.affected == "" && (cfg.Interactive || cfg.VerifyCmd == "") && config.VerifyCommandFromEnv() == "" {
		plan.affected = eff.AffectedCommand
	}
	if strings.Contains(eff.FilterCommand, verifier.FilterPlaceholder) {
		plan.filter = eff.FilterCommand
	}
	plan.mayPropose = cfg.AskUser != nil && !cfg.NoProject && plan.affected == "" && !affectedDeclined && config.VerifyCommandFromEnv() == ""
	plan.start(ctx)
	reg.Register(plan.finishTool(ctx))

	askedForProposal := false
	// missingReview keeps a goal from ending before the model looked at its mock-ups. That
	// takes rounds, so it does not start when hardly any are left.
	missingReview := func(round int) string {
		if cfg.DisablePreview || !cfg.RegisterAllTools || round+1+minReviewRounds > caps.MaxToolRounds {
			return ""
		}
		return toolEnv.MissingReview()
	}
	failedRevision, failedCommands := -1, 0
	var lastFailed map[string]verifier.Result
	openingNote := runningNote(background.Live())

	overflowRetries := 0
	maxOutputTokens := func() int { return max(outputCap(caps, model), outputFloor) }

	// protocol is how the present model gets its tools. It is empty until that is known.
	protocol := ""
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
		if in.HasEscalatedRole && caps.CostBudgetUSD > 0 {
			rates := router.RatesFromModel(escalatedModel)
			if !rates.CanEnforce() {
				in.HasEscalatedRole = false
			}
			in.EstimatedNextCostUSD = (float64(estimator.EstimateMessages(history))*rates.InputPerM + float64(outputCap(caps, escalatedModel))*rates.OutputPerM) / 1e6
		}
		dec := router.ShouldEscalate(in)
		if !dec.Escalate {
			if in.ForceUser {
				reason := dec.Reason
				switch {
				case noEscalation != nil:
					reason = noEscalation.Error()
				case reason == "budget_skip":
					reason = "the stronger model does not fit the remaining cost budget"
				case reason == "":
					reason = "the stronger model has no price, so the cost budget can't be kept"
				}
				recordChatLog(database, chatID, "warn", "not escalated", "router", reason)
				emit(observability.EscalateSkippedEvent(reason))
			}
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
		model, reachable = windows.apply(ctx, escalatedModel, escalatedProv), escalatedProv
		activeProv = newProvider(escalatedProv, model, "escalated", contextWindow)
		servedWindow, outputFloor, overflowRetries = 0, 0, 0
		protocol = ""
		emit(observability.StateTransitionEvent(StateEscalating, StateActing, "model_swapped"))
		return true
	}

	emitCompact := func(before, after int) {
		_ = tw.Append(observability.CompactEvent(before, after))
		payload, err := json.Marshal(map[string]int{"tokens_before": before, "tokens_after": after})
		if err != nil {
			warnDB(err)
			return
		}
		warnDB(database.RecordEvent(chatID, db.Event{Kind: "compact", Payload: payload}))
	}
	compactHistory := func(msgs []provider.Message, budget, window int) []provider.Message {
		if cfg.DisableCompaction {
			return msgs
		}
		next := contextengine.CompactHistory(msgs, budget, window, estimator)
		if historyChanged(msgs, next) {
			emitCompact(estimator.EstimateMessages(msgs), estimator.EstimateMessages(next))
			shortened = shortened.Note(msgs, next, model.Capabilities.ContextWindow)
		}
		return next
	}

	costOf := func(input, output int) float64 {
		rates := router.RatesFromModel(model)
		return (float64(input)*rates.InputPerM + float64(output)*rates.OutputPerM) / 1e6
	}
	affordable := func(calls, input, output int) bool {
		return budget.FitsModelCall(calls*input, calls*output) && budget.FitsCost(float64(calls)*costOf(input, output))
	}

	chooseProtocol := func() string {
		if known, ok := protocols.known(model); ok {
			return known
		}
		assumed := model.Capabilities.ToolProtocol
		unpriced := caps.CostBudgetUSD > 0 && !router.RatesFromModel(model).CanEnforce()
		if cfg.DisableToolTrial || unpriced || !affordable(1, trialInput, trialOutput) {
			return assumed
		}
		found, err := protocols.try(ctx, model, newProvider(reachable, model, "tool_trial", nil))
		if err != nil {
			recordChatLog(database, chatID, "warn", "could not find out whether the model calls tools natively", "provider", err.Error())
			return found
		}
		recordChatLog(database, chatID, "info", "tool protocol of "+model.Model+": "+found, "provider", "")
		return found
	}

	pause := func(o Outcome, limit, detail string) (Outcome, error) {
		if err := ctx.Err(); err != nil && errors.Is(err, context.Canceled) {
			return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
		}
		history = currentPictures(history, ws.Root(), seesPictures)
		ask := provider.Message{Role: "user", Content: summaryRequest(limit)}
		maxOutput := maxOutputTokens()
		sent := append(slices.Clone(history), ask)
		if input := estimator.EstimateMessages(sent); !affordable(1, input, maxOutput) && !cfg.DisableCompaction {
			room := budget.Remaining - maxOutput - estimator.EstimateMessages([]provider.Message{ask})
			sent = append(contextengine.CompactToFit(history, min(room, input/2), estimator), ask)
		}
		if affordable(1, estimator.EstimateMessages(sent), maxOutput) {
			history = append(history, ask)
			appendMsg(ask)
			sentParts = contextengine.ConversationParts(sent)
			onDelta, endReply := liveReply(cfg.OnDelta)
			resp, err := activeProv.Complete(ctx, provider.Request{
				ModelID:         model.Model,
				Messages:        sent,
				MaxOutputTokens: maxOutput,
				OnDelta:         onDelta,
			})
			endReply()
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
		o.State, o.ExitCode = StatePaused, 0
		emit(observability.StateTransitionEvent(state, o.State, o.Reason))
		return finish(o, detail), nil
	}
	outOfBudget := func(limit, detail string) (Outcome, error) {
		o := Outcome{State: StateFailed, Reason: reasonBudgetExhausted, ExitCode: 1, Limit: limit}
		if !cfg.Interactive {
			return finish(o, detail), nil
		}
		return pause(o, limit, detail)
	}

	for round := 0; (round < caps.MaxToolRounds || state == StateVerifying) && state != StateDone && state != StateFailed && state != StateCancelled; round++ {
		if err := ctx.Err(); err != nil {
			if errors.Is(err, context.Canceled) {
				return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
			}
			return finish(Outcome{State: StateFailed, Reason: "setup", ExitCode: 1}, err.Error()), err
		}
		if chatDeleted(database, chatID) {
			return finish(deletedOutcome, ""), ErrDeleted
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
			if protocol == "" {
				protocol = chooseProtocol()
				if err := ctx.Err(); errors.Is(err, context.Canceled) {
					return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
				}
			}
			window := contextWindow()
			if !budget.Compacted {
				if whole, ok := shortened.Restore(history, model.Capabilities.ContextWindow); ok {
					history, shortened = whole, contextengine.Shortened{}
				}
			}
			history = currentPictures(history, ws.Root(), seesPictures)
			history = compactHistory(history, contextengine.HistoryBudget(window, goalSkills.Loaded(), estimator), window)
			turn := contextengine.BuildTurn(contextengine.TurnInput{
				Goal:              cfg.Goal,
				History:           history,
				ToolProtocol:      protocol,
				PromptVariant:     model.Capabilities.PromptVariant,
				ToolSpecs:         reg.Specs(),
				WorkspaceRoot:     ws.Root(),
				RepoMap:           repoMap,
				Skills:            goalSkills.All(),
				LoadedSkills:      goalSkills.Loaded(),
				DesignFile:        designFile,
				Mockup:            cfg.Mockup,
				Trusted:           trusted,
				NoProject:         cfg.NoProject,
				Phase:             phase,
				ContextWindow:     window,
				Estimator:         estimator,
				ToolRounds:        session.ToolRounds,
				MaxToolRounds:     caps.MaxToolRounds,
				Parallel:          model.Capabilities.ParallelToolCalls,
				DisableCompaction: cfg.DisableCompaction,
			})
			sentNote := openingNote
			if openingNote != "" {
				turn.Messages[len(turn.Messages)-1].Content = openingNote + turn.Messages[len(turn.Messages)-1].Content
				openingNote = ""
			}
			rates := router.RatesFromModel(model)
			calls := callsToFit(cfg.Interactive, session.ToolRounds)
			if outputFloor > 0 && !affordable(calls, turn.EstimatedInputTokens, outputFloor) {
				outputFloor = -1
			}
			maxOutput := maxOutputTokens()
			if !budget.FitsModelCall(calls*turn.EstimatedInputTokens, calls*maxOutput) {
				if !budget.Compacted {
					history = compactHistory(history, turn.EstimatedInputTokens/2, window)
					budget.Compacted = true
					continue
				}
				return outOfBudget(budget.tokenLimit(), fmt.Sprintf("token budget: %d calls of estimated input %d + max output %d exceed remaining %d", calls, turn.EstimatedInputTokens, maxOutput, budget.Remaining))
			}
			if caps.CostBudgetUSD > 0 && !rates.CanEnforce() {
				return finish(Outcome{State: StateFailed, Reason: reasonBudgetExhausted, ExitCode: 1}, "cost_unknown: no price basis for paid model call"), nil
			}
			estUSD := float64(calls) * costOf(turn.EstimatedInputTokens, maxOutput)
			if !budget.FitsCost(estUSD) {
				return outOfBudget(budget.costLimit(), fmt.Sprintf("cost budget: %d calls estimated %.4f + spent %.4f exceeds cap %.4f", calls, estUSD, budget.CostSpentUSD, caps.CostBudgetUSD))
			}
			onDelta, endReply := liveReply(cfg.OnDelta)
			req := provider.Request{
				ModelID:         model.Model,
				Messages:        turn.Messages,
				Tools:           turn.Tools,
				MaxOutputTokens: maxOutput,
				OnDelta:         onDelta,
			}
			sentParts = turn.Parts
			started := time.Now()
			structuredOutput := cfg.StructuredOutput
			if structuredOutput == "" {
				structuredOutput = model.Capabilities.StructuredOut
			}
			out, resp, err := toolcall.Next(ctx, activeProv, req, toolcall.DispatchInput{
				ToolProtocol:     protocol,
				Phase:            phase,
				Specs:            reg.Specs(),
				StructuredOutput: structuredOutput,
				DisableSalvage:   cfg.DisableSalvage,
			})
			endReply()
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
			var apiErr *provider.APIError
			if errors.As(err, &apiErr) && apiErr.Kind == provider.APIErrorContextLength && !cfg.DisableCompaction && overflowRetries < maxOverflowRetries {
				overflowRetries++
				recordChatLog(database, chatID, "warn", "request too long for the model", "provider", err.Error())
				servedWindow = turn.EstimatedInputTokens
				fixed := turn.EstimatedInputTokens - estimator.EstimateMessages(history)
				before := history
				history = contextengine.CompactToFit(history, turn.EstimatedInputTokens/2-fixed, estimator)
				shortened = shortened.Note(before, history, model.Capabilities.ContextWindow)
				emitCompact(estimator.EstimateMessages(before), estimator.EstimateMessages(history))
				openingNote = sentNote
				continue
			}
			if err == nil || repairableToolErr(err) {
				overflowRetries = 0
			}
			if outputFloor > 0 && errors.As(err, &apiErr) && (apiErr.StatusCode == http.StatusBadRequest || apiErr.StatusCode == http.StatusUnprocessableEntity) {
				recordChatLog(database, chatID, "warn", "raised output limit refused", "provider", err.Error())
				outputFloor = -1
				openingNote = sentNote
				continue
			}
			if outputFloor == 0 && cutOff(resp, err) {
				if raised := min(maxOutput*4, window/2); raised > maxOutput && affordable(calls, turn.EstimatedInputTokens, raised) {
					outputFloor = raised
					recordChatLog(database, chatID, "warn", "reply hit the output limit", "provider", fmt.Sprintf("raised from %d to %d tokens", maxOutput, outputFloor))
					openingNote = sentNote
					continue
				}
			}
			if err != nil && cfg.Interactive && errors.Is(err, toolcall.ErrNoToolCalls) {
				if text := visibleAssistantText(out.Text); text != "" {
					if cfg.OnAssistant != nil {
						cfg.OnAssistant(text)
					}
					msg := provider.Message{Role: "assistant", Content: text, Replay: resp.Replay}
					history = append(history, msg)
					appendMsg(msg)
					if ws.Revision() == failedRevision && session.CommandsRun == failedCommands {
						return finish(Outcome{State: StateFailed, Reason: "verify_failed", ExitCode: 1}, "the model stopped without fixing the failed check"), nil
					}
					if missing := missingReview(round); missing != "" {
						msg := provider.Message{Role: "user", Content: missing}
						history = append(history, msg)
						appendMsg(msg)
						emit(observability.StateTransitionEvent(state, StateActing, "mockup_review"))
						continue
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
				if tryEscalate(router.EscalationInput{ProviderFailed: providerFailure(err)}) {
					recordChatLog(database, chatID, "error", "model call failed", "provider", toolFailureText(err, resp))
					continue
				}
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
			callID := func(i int) string { return fmt.Sprintf("%d.%d", session.ToolRounds, i+1) }
			startTool := func(i int) {
				if call := out.Calls[i]; cfg.OnTool != nil {
					cfg.OnTool(ToolActivity{ID: callID(i), Name: call.Name, Args: call.Arguments})
				}
			}
			noteTool := func(i int, res tools.Result, took time.Duration) {
				call := out.Calls[i]
				if res.Live {
					loops.Forget(call)
				} else {
					loops.RecordResult(call, res.OK)
				}
				ev := observability.ToolResultEvent(call.Name, session.ToolRounds, res.OK, res.ApplyStrategy, took.Milliseconds())
				if cfg.TraceToolDetails {
					ev.Output = traceText(res.Text)
				}
				emit(ev)
				if cfg.OnTool != nil {
					cfg.OnTool(ToolActivity{ID: callID(i), Name: call.Name, Args: call.Arguments, Done: true, OK: res.OK, Output: res.Text, Images: res.Images, Unseen: len(res.Images) > 0 && !seesPictures()})
				}
				history = contextengine.AppendToolResult(history, call.ID, call.Name, res.Text, res.Images...)
				appendMsg(history[len(history)-1])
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
			rejectCall := func(i int, msg string) {
				startTool(i)
				noteTool(i, tools.Fail(toolEnv, out.Calls[i].Name, msg), 0)
				emit(observability.StateTransitionEvent(state, StateActing, ""))
				state = StateActing
			}
			skipAfter := func(i int, msg string) {
				for later := i + 1; later < len(out.Calls); later++ {
					noteCall(out.Calls[later])
					startTool(later)
					noteTool(later, tools.Fail(toolEnv, out.Calls[later].Name, msg), 0)
				}
			}

			checkpoints.Begin()
			for i, call := range out.Calls {
				noteCall(call)
				if i >= toolcall.MaxBatchCalls {
					rejectCall(i, fmt.Sprintf("not run: at most %d tool calls run per turn", toolcall.MaxBatchCalls))
					continue
				}
				loops.RecordToolCall(call.Name, call.Arguments, ws.Revision())
				if err := reg.Check(call.Name, phase); err != nil {
					rejectCall(i, err.Error())
					continue
				}
				tool, err := reg.Get(call.Name)
				if err != nil {
					rejectCall(i, err.Error())
					continue
				}
				if call.Name == "finish" {
					if missing := missingReview(round); missing != "" {
						rejectCall(i, missing)
						continue
					}
				}
				startTool(i)
				toolStarted := time.Now()
				res, err := tool.Run(ctx, toolEnv, call.Arguments)
				took := time.Since(toolStarted)
				if err := checkpoints.Seal(); err != nil {
					recordChatLog(database, chatID, "warn", "checkpoint not completed", call.Name, err.Error())
				}
				if err != nil {
					noteTool(i, tools.Fail(toolEnv, call.Name, err.Error()), took)
					skipAfter(i, "not run")
					return finish(Outcome{State: StateFailed, Reason: "tool_error", ExitCode: 1}, err.Error()), err
				}
				noteTool(i, res, took)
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
					skipAfter(i, "not run: finish was called earlier in this batch")
					break
				}
				emit(observability.StateTransitionEvent(state, StateActing, ""))
				state = StateActing
			}

		case StateVerifying:
			if cfg.NoProject && !verifyOK {
				emit(observability.StateTransitionEvent(state, StateDone, ReasonNothingToCheck))
				return finish(Outcome{State: StateDone, Reason: ReasonNothingToCheck}, ""), nil
			}
			if proposal := session.AffectedProposal; proposal != "" && plan.mayPropose {
				session.AffectedProposal = ""
				command, err := plan.answerProposal(ctx, cfg.AskUser, proposal)
				if err != nil {
					if ctx.Err() != nil {
						return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
					}
					return finish(Outcome{State: StateFailed, Reason: "no_verify_command", ExitCode: 3}, err.Error()), err
				}
				userAffected, affectedDeclined = command, command == "" && !plan.mayPropose
				reg.Register(plan.finishTool(ctx))
			}
			if !verifyOK {
				verifyArgv, verifyOK = verifier.Resolve(ws.Root(), verifyOpt)
				plan.full = verifyArgv
			}
			step := plan.next(ctx, session)
			if step.scope == scopeFull && !verifyOK {
				if cfg.AskUser == nil {
					emit(observability.StateTransitionEvent(state, StateDone, "unverified"))
					return finish(Outcome{State: StateDone, Reason: "unverified", ExitCode: exitNotVerified, Unchecked: NoVerifyCommandDetail}, NoVerifyCommandDetail), nil
				}
				if session.VerifyProposal == "" && !askedForProposal && round+1 < caps.MaxToolRounds {
					askedForProposal = true
					msg := provider.Message{Role: "user", Content: proposeVerifyCommand}
					history = append(history, msg)
					appendMsg(msg)
					emit(observability.StateTransitionEvent(state, StateActing, "no_verify_command"))
					state = StateActing
					continue
				}
				command, err := askVerifyCommand(ctx, cfg.AskUser, session.VerifyProposal)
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
				plan.full = verifyArgv
				step = plan.next(ctx, session)
			}
			if step.ask != "" && round+1 >= caps.MaxToolRounds {
				step = checkStep{unverified: "the change was not checked: the full check is too slow, and no rounds were left to pick tests"}
			}
			if ctx.Err() != nil {
				continue
			}
			if step.unverified != "" {
				emit(observability.StateTransitionEvent(state, StateDone, "unverified"))
				return finish(Outcome{State: StateDone, Reason: "unverified", ExitCode: exitNotVerified, Unchecked: step.unverified}, step.unverified), nil
			}
			if step.ask != "" {
				msg := provider.Message{Role: "user", Content: step.ask}
				history = append(history, msg)
				appendMsg(msg)
				reg.Register(plan.finishTool(ctx))
				emit(observability.StateTransitionEvent(state, StateActing, "pick_tests"))
				state = StateActing
				continue
			}
			session.VerifyAttempts++
			if session.VerifyAttempts > caps.MaxVerifyAttempts {
				return finish(Outcome{State: StateFailed, Reason: "verify_exhausted", ExitCode: 1}, fmt.Sprintf("attempts %d max %d", session.VerifyAttempts, caps.MaxVerifyAttempts)), nil
			}
			var failed []verifier.Result
			hung := false
			left := plan.limit
			for _, argv := range step.argvs {
				release, err := cfg.TakeTurn.Wait(ctx, argv, left)
				if err != nil {
					return finish(Outcome{State: StateCancelled, Reason: "user_cancel", ExitCode: 130}, err.Error()), nil
				}
				if cfg.OnCheckStart != nil {
					cfg.OnCheckStart(slices.Clone(argv))
				}
				var tested workspace.Identity
				if step.scope == scopeFull {
					tested = records.identify(ctx)
				}
				started := time.Now()
				processes.Pause()
				vres, err := verifier.Run(ctx, ws.Root(), argv, left)
				release()
				if err != nil {
					if cfg.Processes != nil {
						processes.Resume()
					}
					return finish(Outcome{State: StateFailed, Reason: "verify_error", ExitCode: 1}, err.Error()), err
				}
				if vres.TimedOut {
					vres.Timeout = plan.limit
				}
				verifyEvent := observability.VerifyRunEvent(vres.Command, vres.ExitCode, vres.Passed, vres.DurationMS)
				if cfg.TraceToolDetails {
					verifyEvent.Output = traceText(vres.Excerpt)
				}
				emit(verifyEvent)
				if cfg.OnCheck != nil {
					cfg.OnCheck(vres)
				}
				if step.scope == scopeFull {
					records.send(ctx, tested, started, vres)
				}
				if !vres.Passed {
					failed = append(failed, vres)
				}
				left = max(left-time.Since(started), time.Second)
				if vres.TimedOut {
					hung = true
					break
				}
			}
			if cfg.Processes != nil || len(failed) > 0 {
				processes.Resume()
			}
			if len(failed) == 0 {
				plan.passed(ctx, step)
				switch step.scope {
				case scopeAffected:
					emit(observability.StateTransitionEvent(state, StateDone, ReasonAffectedPassed))
					return finish(Outcome{State: StateDone, Reason: ReasonAffectedPassed}, ""), nil
				case scopePicked:
					emit(observability.StateTransitionEvent(state, StateDone, ReasonPickedPassed))
					return finish(Outcome{State: StateDone, Reason: ReasonPickedPassed, ExitCode: exitNotVerified, Unchecked: pickedDetail(session.Picked)}, ""), nil
				}
				session.PendingVerify = false
				session.ConsecutiveVerifyFails = 0
				session.EverVerifyPassed = true
				emit(observability.StateTransitionEvent(state, StateDone, "verified"))
				state = StateDone
			} else {
				session.ConsecutiveVerifyFails++
				failedRevision, failedCommands = ws.Revision(), session.CommandsRun
				failure := failedRuns(failed)
				claimed := session.PreexistingFailures
				session.PreexistingFailures = false
				if claimed && lastFailed != nil {
					compared := compareRuns(lastFailed, failed)
					if compared.Same {
						emit(observability.StateTransitionEvent(state, StateDone, ReasonPreexistingFailures))
						return finish(Outcome{State: StateDone, Reason: ReasonPreexistingFailures, ExitCode: exitNotVerified}, failure), nil
					}
					failure += newFailuresText(compared.New)
				}
				if !hung {
					failure += olderFailures
				}
				lastFailed = map[string]verifier.Result{}
				for _, res := range failed {
					lastFailed[tools.FormatCommand(res.Command)] = res
				}
				note, giveUp := plan.failed(step, hung, session)
				failure += note
				recordChatLog(database, chatID, "warn", "verify failed", "verify", fmt.Sprintf("exit %d\n%s", failed[0].ExitCode, failure))
				if !cfg.DisableVerificationFeedback {
					history = appendVerifyFailure(history, failure)
					appendMsg(history[len(history)-1])
				}
				if giveUp && !plan.strict && step.scope != scopePicked {
					detail := plan.cannotPick(step.command)
					emit(observability.StateTransitionEvent(state, StateDone, "unverified"))
					return finish(Outcome{State: StateDone, Reason: "unverified", ExitCode: exitNotVerified, Unchecked: detail}, failure), nil
				}
				if giveUp {
					return finish(Outcome{State: StateFailed, Reason: "verify_timeout", ExitCode: 1}, failure), nil
				}
				if hung && !plan.strict {
					failedRevision = -1
					reg.Register(plan.finishTool(ctx))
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
		switch {
		case session.EverVerifyPassed:
			reason = "verified"
		case ws.Revision() > 0:
			reason = ReasonOnlyMockups
		}
		return finish(Outcome{State: StateDone, Reason: reason, ExitCode: 0}, ""), nil
	}
	o := Outcome{State: StateFailed, Reason: "tool_rounds_exhausted", ExitCode: 1}
	detail := fmt.Sprintf("rounds %d max %d", session.ToolRounds, caps.MaxToolRounds)
	if !cfg.Interactive {
		return finish(o, detail), nil
	}
	return pause(o, "tool round limit", detail)
}

// maxOverflowRetries is how often in a row a request that the server refused as
// too long is shortened and sent again.
const maxOverflowRetries = 2

// minReviewRounds is what a review of a mock-up needs: a change, a look and the end.
const minReviewRounds = 3

// cutOff reports whether the reply hit the output limit before it held a usable
// tool call.
func cutOff(resp provider.Response, err error) bool {
	if resp.FinishReason != "length" {
		return false
	}
	return repairableToolErr(err) || slices.ContainsFunc(resp.ToolCalls, func(call provider.ToolCall) bool {
		return !json.Valid(call.Arguments)
	})
}

func openHistory(path, workspace string) (*db.DB, error) {
	if path == "" {
		return db.OpenFor(workspace)
	}
	return db.OpenAt(path)
}

const reasonBudgetExhausted = "budget_exhausted"

// callsToFit is how many calls like the next one the budget must hold. Once an interactive
// goal did some work, it keeps one back, so that the model can still say where it stopped.
func callsToFit(interactive bool, toolRounds int) int {
	if interactive && toolRounds > 0 {
		return 2
	}
	return 1
}

func summaryRequest(limit string) string {
	return "You reached the " + limit + ". Briefly summarize what you changed, what is left, and the next step."
}

func visibleAssistantText(text string) string {
	text = strings.TrimSpace(text)
	if text == "" || strings.HasPrefix(text, "{") || strings.HasPrefix(text, "[") {
		return ""
	}
	return text
}
