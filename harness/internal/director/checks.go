package director

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/impl"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
	"github.com/angelrdavila/muxon/harness/internal/workspace"
)

const (
	// ReasonAffectedPassed ends a goal that passed the project's command for affected
	// tests, which is not the whole check.
	ReasonAffectedPassed = "affected_tests_passed"

	// ReasonPickedPassed ends a goal that passed only the tests that the model picked,
	// because the check is too slow.
	ReasonPickedPassed = "picked_tests_passed"

	// AffectedPassedDetail tells the user what such a run did not prove.
	AffectedPassedDetail = "only the tests that the change affects ran, as the affected_command chose them, not the full check"

	// maxPickedTests keeps a list of tests shorter than a suite.
	maxPickedTests = 30
	// maxPickRequests is how often in a goal the model is told what is wrong with its tests.
	maxPickRequests = 3
	// maxShownFailures is how many failed commands of one check the model sees.
	maxShownFailures = 3

	affectedQuestion     = "The model found a command that runs only the tests that a change affects. Should it check the changes of this session, instead of the normal check? To always use it, set affected_command under [verify] in muxon.toml."
	normalCheckChoice    = "Use the normal check"
	noPickedTestsMessage = "If no test covers the change, call finish without tests. The goal then ends as not verified."
)

// checkScope is how much of the project a check covers.
type checkScope int

const (
	scopeFull checkScope = iota
	scopeAffected
	scopePicked
)

// checkStep is what has to happen before a goal can end.
type checkStep struct {
	scope checkScope
	// command names the check, also when its arguments differ from run to run.
	command string
	argvs   [][]string
	// ask is what the model has to do first.
	ask string
	// unverified says why the goal ends without a check.
	unverified string
}

// checkPlan chooses between the full check of a project, its command for affected tests and
// tests that the model picks.
type checkPlan struct {
	ws        *workspace.Workspace
	env       *tools.Env
	root      string
	base      string
	limit     time.Duration
	testPaths *verifier.TestPaths

	full     []string
	affected string
	filter   string
	// strict means that nothing replaces the full check.
	strict bool
	// mayPropose is set while the user can be asked about a command for affected tests.
	mayPropose bool
	// mayApprove is set when the user can be asked about a command for picked tests.
	mayApprove bool

	slow     map[string]bool
	timeouts map[string]timedOut
	// pickTimeouts counts how often in a row picked tests did not finish.
	pickTimeouts int
	// asked is set once the model knows that it can pick tests.
	asked    bool
	requests int
}

// timedOut counts timeouts of one check in a row, and says what was there at the last one.
type timedOut struct {
	count, revision, commands int
}

// start reads what has to be known before the goal changes anything.
func (p *checkPlan) start(ctx context.Context) {
	p.slow, p.timeouts = map[string]bool{}, map[string]timedOut{}
	if p.strict || p.affected == "" && !p.mayPropose {
		return
	}
	base, err := git.Head(ctx, p.root)
	if err == nil {
		p.base = base
	}
}

func (p *checkPlan) canPick() bool { return p.filter != "" || p.mayApprove }

// finishTool returns the finish tool with the arguments that the goal needs now.
func (p *checkPlan) finishTool(ctx context.Context) tools.Tool {
	if p.strict {
		return impl.NewFinish()
	}
	asks := impl.FinishAsks{Affected: p.mayPropose}
	if command, _ := p.current(ctx); p.suspect(ctx, command) {
		asks.Tests, asks.TestsCommand = p.filter != "", p.filter == "" && p.mayApprove
	}
	return impl.NewFinishAsking(asks)
}

// current returns the check that would run now, without regard to how long it takes. The
// command for affected tests gives way to the full check when it could miss a test.
func (p *checkPlan) current(ctx context.Context) (command string, step checkStep) {
	if p.affected != "" && !p.strict {
		argv, err := verifier.AffectedArgv(p.affected, p.changes(ctx, p.affected))
		if err == nil {
			return p.affected, checkStep{scope: scopeAffected, command: p.affected, argvs: [][]string{argv}}
		}
		slog.Debug("the full check runs instead of the one for affected tests", "err", err)
	}
	command = tools.FormatCommand(p.full)
	return command, checkStep{scope: scopeFull, command: command, argvs: [][]string{p.full}}
}

// changes describes the change, as far as command needs it.
func (p *checkPlan) changes(ctx context.Context, command string) verifier.ChangeSet {
	set := verifier.ChangeSet{Base: p.base}
	if strings.Contains(command, verifier.FilesPlaceholder) {
		set.Files, set.Deleted, set.Incomplete = p.changedFiles(ctx)
	}
	return set
}

// changedFiles asks git, and adds what the harness wrote itself, which git may ignore.
// Without git, only the harness knows what changed.
func (p *checkPlan) changedFiles(ctx context.Context) (files []string, deleted, incomplete bool) {
	own, complete := p.ws.ChangedPaths()
	inGit := false
	if p.base != "" {
		changed, gone, err := git.ChangedSince(ctx, p.root, p.base)
		if err == nil {
			inGit, files, deleted = true, changed, len(gone) > 0
		}
	}
	for _, file := range own {
		switch _, err := p.ws.ReadHash(path.Join(p.root, file)); {
		case err == nil:
			files = append(files, file)
		case !inGit:
			deleted = true
		}
	}
	files = slices.DeleteFunc(files, func(file string) bool { return strings.HasPrefix(file, ".muxon/") })
	slices.Sort(files)
	return slices.Compact(files), deleted, !inGit && !complete
}

// suspect reports whether command may be too slow to wait for.
func (p *checkPlan) suspect(ctx context.Context, command string) bool {
	return p.timeouts[command].count > 0 || p.isSlow(ctx, command)
}

// isSlow reports whether command was too slow in an earlier goal.
func (p *checkPlan) isSlow(ctx context.Context, command string) bool {
	if command == "" {
		return false
	}
	slow, known := p.slow[command]
	if !known {
		slow = config.IsSlowCheck(func() string { return p.project(ctx) }, command, p.limit)
		p.slow[command] = slow
	}
	return slow
}

// project names the repository, so that its worktrees share what is known about it.
func (p *checkPlan) project(ctx context.Context) string {
	if folder, err := git.CommonFolder(ctx, p.root); err == nil {
		return folder
	}
	return p.root
}

// next returns how the change is checked now.
func (p *checkPlan) next(ctx context.Context, session *tools.SessionState) checkStep {
	command, step := p.current(ctx)
	if p.strict || !p.suspect(ctx, command) {
		return step
	}
	if p.canPick() && !session.Picked.Empty() {
		return p.picked(ctx, session)
	}
	last := p.timeouts[command]
	if !p.isSlow(ctx, command) && last.count == 1 && (last.revision != p.ws.Revision() || last.commands != session.CommandsRun) {
		return step
	}
	if p.canPick() && !p.asked {
		p.asked = true
		return checkStep{ask: fmt.Sprintf("The check of this project, %s, is too slow: it did not finish within %s.\n\n%s", command, p.limit, p.pickRequest())}
	}
	if !p.canPick() {
		return checkStep{unverified: p.cannotPick(command)}
	}
	return checkStep{unverified: p.tooSlow(command) + ", and no test was picked instead"}
}

func (p *checkPlan) tooSlow(command string) string {
	return fmt.Sprintf("the change was not checked: %s did not finish within %s", command, p.limit)
}

// cannotPick says why nothing took the place of a check that is too slow.
func (p *checkPlan) cannotPick(command string) string {
	return p.tooSlow(command) + ", and without a filter_command under [verify] in muxon.toml no tests can be picked instead"
}

// pickRequest tells the model how to name what is worth running.
func (p *checkPlan) pickRequest() string {
	var b strings.Builder
	if p.mayPropose {
		b.WriteString("Look in AGENTS.md, the README, the CI config and the build files for the project's own command that runs only the tests that a change affects. If there is one, call finish with affected_command set to it. Otherwise find ")
	} else {
		b.WriteString("Find ")
	}
	b.WriteString("the tests that cover your change: those of the code that you changed, and those of the code that uses it, also indirectly. ")
	if p.filter != "" {
		fmt.Fprintf(&b, "Call finish with tests set to them. Each takes the place of %s in: %s\n", verifier.FilterPlaceholder, p.filter)
	} else {
		b.WriteString("Call finish with tests_command set to one command that runs only them. It runs without a shell.\n")
	}
	b.WriteString("Include every test file that you changed, and set tests_reason. Don't guess names: look at the tests first. " + noPickedTestsMessage)
	return b.String()
}

// picked checks what the model picked before it runs.
func (p *checkPlan) picked(ctx context.Context, session *tools.SessionState) checkStep {
	argvs, err := p.pickedArgvs(ctx, session.Picked)
	if err == nil {
		return checkStep{scope: scopePicked, argvs: argvs}
	}
	session.Picked = tools.PickedTests{}
	p.requests++
	if p.requests >= maxPickRequests {
		return checkStep{unverified: "the change was not checked: the full check is too slow, and the tests that the model picked could not run: " + err.Error()}
	}
	return checkStep{ask: "muxon did not run the tests that you picked: " + err.Error() + "\n\n" + p.pickRequest()}
}

func (p *checkPlan) pickedArgvs(ctx context.Context, picked tools.PickedTests) ([][]string, error) {
	var argvs [][]string
	names := slices.Clone(picked.Tests)
	if p.filter != "" {
		slices.Sort(names)
		names = slices.Compact(names)
		if len(names) > maxPickedTests {
			return nil, fmt.Errorf("%d tests are too many, at most %d are run; name folders or groups of tests if the command takes them", len(names), maxPickedTests)
		}
		for _, name := range names {
			argv, err := verifier.FilterArgv(p.filter, name)
			if err != nil {
				return nil, fmt.Errorf("%q: %w", name, err)
			}
			argvs = append(argvs, argv)
		}
	} else {
		argv := verifier.SplitCommand(picked.Command)
		if !verifier.CommandExists(argv) {
			return nil, fmt.Errorf("the program of %q was not found", picked.Command)
		}
		argvs, names = [][]string{argv}, verifier.CommandPicks(argv)
	}
	if missing := p.missingTests(ctx, names); len(missing) > 0 {
		return nil, fmt.Errorf("they leave out test files that you changed: %s. Add them, or the folder they are in", strings.Join(missing, ", "))
	}
	if p.filter == "" {
		if err := p.env.ApproveCommand(ctx, ".", argvs[0]); err != nil {
			return nil, err
		}
	}
	return argvs, nil
}

// missingTests returns the changed test files that names leave out.
func (p *checkPlan) missingTests(ctx context.Context, names []string) []string {
	var missing []string
	files, _, _ := p.changedFiles(ctx)
	for _, file := range files {
		if !p.testPaths.Match(path.Base(file)) {
			continue
		}
		content, err := p.ws.ReadFile(file)
		if err == nil && !verifier.Names(names, file, content) {
			missing = append(missing, file)
		}
	}
	return missing
}

// failed notes a check that did not pass, and returns what the model has to know about it
// beyond the output. giveUp reports that running it again makes no sense, and nothing else
// can take its place.
func (p *checkPlan) failed(ctx context.Context, step checkStep, hung bool, session *tools.SessionState) (note string, giveUp bool) {
	if step.scope == scopePicked {
		if !hung {
			p.pickTimeouts = 0
			return "\n\nThese were the tests that you picked. They run again when you call finish, unless you pick others.", false
		}
		p.pickTimeouts++
		return "", p.pickTimeouts > 1
	}
	if !hung {
		delete(p.timeouts, step.command)
		return "", false
	}
	last := p.timeouts[step.command]
	last.count++
	last.revision, last.commands = p.ws.Revision(), session.CommandsRun
	p.timeouts[step.command] = last
	if p.strict || !p.canPick() {
		return "", last.count > 1
	}
	p.asked = true
	note = "\n\nmuxon can't tell whether your change made it hang or it is always this slow. "
	if last.count == 1 {
		note += "If your change may be the cause, fix that and call finish: the same check runs once more. If not, don't wait for it again. "
	}
	return note + p.pickRequest(), false
}

// passed remembers how long the checks of this goal take, for the next goals.
func (p *checkPlan) passed(ctx context.Context, step checkStep) {
	if p.strict {
		return
	}
	var err error
	if step.scope == scopeFull {
		if p.suspect(ctx, step.command) {
			err = config.SetSlowCheck(p.project(ctx), step.command, p.limit, false)
		}
	} else {
		for command := range p.timeouts {
			if command != step.command {
				err = errors.Join(err, config.SetSlowCheck(p.project(ctx), command, p.limit, true))
			}
		}
	}
	if err != nil {
		slog.Warn("could not save how long the check takes", "err", err)
	}
}

// answerProposal asks the user about the model's command for affected tests. It returns the
// command if the user wants it or typed another.
func (p *checkPlan) answerProposal(ctx context.Context, ask func(context.Context, string, []string) (string, error), proposal string) (string, error) {
	if !verifier.CommandExists(verifier.SplitCommand(proposal)) {
		return "", nil
	}
	question := affectedQuestion
	for {
		answer, err := ask(ctx, question, []string{proposal, normalCheckChoice})
		if err != nil {
			return "", fmt.Errorf("ask for the command for affected tests: %w", err)
		}
		answer = strings.TrimSpace(answer)
		argv := verifier.SplitCommand(answer)
		switch {
		case answer == normalCheckChoice || len(argv) == 0:
			p.mayPropose = false
			return "", nil
		case verifier.CommandExists(argv):
			p.mayPropose, p.affected, p.asked = false, answer, false
			return answer, nil
		}
		question = fmt.Sprintf("%q was not found on PATH. %s", argv[0], affectedQuestion)
	}
}

// pickedDetail tells the user which tests ran, why, and what that leaves open.
func pickedDetail(picked tools.PickedTests) string {
	what := picked.Command
	if len(picked.Tests) > 0 {
		what = strings.Join(picked.Tests, ", ")
	}
	text := "the full check is too slow, so only tests that the model picked ran: " + what
	if picked.Reason != "" {
		text += " (" + strings.TrimSuffix(picked.Reason, ".") + ")"
	}
	return text + ". muxon can't tell whether they cover the change, so run the full check elsewhere, for example in CI"
}

// failedRuns describes the failed commands of one check to the model.
func failedRuns(failed []verifier.Result) string {
	var parts []string
	for _, res := range failed[:min(len(failed), maxShownFailures)] {
		parts = append(parts, verifier.FormatVerifyFailure(res))
	}
	if more := len(failed) - len(parts); more > 0 {
		parts = append(parts, fmt.Sprintf("%d more commands failed.", more))
	}
	return strings.Join(parts, "\n\n")
}

// compareRuns is [verifier.Compare] for a check of several commands.
func compareRuns(before map[string]verifier.Result, failed []verifier.Result) verifier.Comparison {
	all := verifier.Comparison{Same: true}
	for _, res := range failed {
		one := verifier.Compare(before[tools.FormatCommand(res.Command)], res)
		all.Same = all.Same && one.Same
		all.New = append(all.New, one.New...)
	}
	return all
}
