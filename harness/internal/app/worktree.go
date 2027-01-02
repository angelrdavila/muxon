package app

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log/slog"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/chatdir"
	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/contextengine"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/reach"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/session"
	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/subproc"
	"github.com/angelrdavila/muxon/harness/internal/verifier"
	"github.com/angelrdavila/muxon/harness/internal/worktree"
)

const (
	// projectEnv tells the setup command where the project of the worktree is.
	projectEnv = "MUXON_PROJECT"
	// setupTimeout is how long the setup command may run when the config does not say.
	setupTimeout = 10 * time.Minute
	// setupOutput is how much of its output is kept.
	setupOutput = 4096
)

// Worktree is the git worktree that a session works in, so that it can work at the same time as
// another session of the project. Only this package makes one.
type Worktree struct {
	// Project is the folder of the project that lists the session.
	Project string
	// Folder is the workspace of the session.
	Folder string
	// Root is the top folder of the worktree. Folder is below it if the project is a part of
	// a repository.
	Root string
	// Branch is the one that the worktree was made with.
	Branch string
	// Problems say what the worktree lacks. They are known only when it is new.
	Problems []string

	// trusted is set when trust in the project holds here too.
	trusted bool
	setUp   bool
	// id is the session that it was made for, and made is set as long as it is new.
	id   string
	made *worktree.Worktree
}

// WorktreeOptions says which worktree [NewWorktree] makes.
type WorktreeOptions struct {
	// Project is the folder to work on. It can be a worktree of muxon itself: then the new one
	// starts at what that has, and belongs to the same project.
	Project string
	// Uncommitted copies the changes that are not committed, without those that git ignores.
	Uncommitted bool
	// Trusted is set when the user trusts the project for now.
	Trusted bool
}

// NewWorktree makes a worktree on a new branch for a new session, which starts with [Open] or
// [NewSession]. It leaves the files, the index and the branches of the project as they are.
// It returns an error that wraps [ErrUntrusted] if the user does not trust the project, because
// git runs the programs that the settings of a repository name.
func NewWorktree(ctx context.Context, opt WorktreeOptions) (*Worktree, error) {
	from, err := WorktreeOf(ctx, opt.Project)
	if err != nil {
		return nil, err
	}
	if !opt.Trusted && !from.trustedNow() && !security.IsTrustedRoot(opt.Project) {
		return nil, fmt.Errorf("%w: %s. A new worktree needs that, because git runs programs that the project can choose", ErrUntrusted, opt.Project)
	}
	id := session.NewID()
	root, err := worktree.Path(opt.Project, id)
	if err != nil {
		return nil, err
	}
	project := opt.Project
	if from != nil {
		project = from.Project
	}
	made, err := worktree.Create(ctx, worktree.Options{Project: opt.Project, Root: root, Name: id, Uncommitted: opt.Uncommitted})
	if err != nil {
		return nil, fmt.Errorf("no worktree was made: %w", err)
	}
	w := &Worktree{
		Project: project, Folder: made.Folder, Root: made.Root, Branch: made.Branch, Problems: made.Problems,
		trusted: (from == nil || from.trusted) && len(trustDiffers(opt.Project, made.Folder)) == 0, id: id, made: made,
	}
	if err := w.save(ctx); err != nil {
		return nil, errors.Join(fmt.Errorf("no worktree was made: %w", err), made.Remove(ctx))
	}
	return w, nil
}

// CanHaveWorktree reports whether the project is in a git repository, which [NewWorktree] needs.
// A chat without a project is in none, also if muxon's home folder is.
func CanHaveWorktree(project string) bool {
	return !chatdir.Contains(project) && git.InRepository(project)
}

// CouldHaveWorktree is [CanHaveWorktree] when somebody last looked at the project with
// [reach.Look]. It does not touch the project, so it is for where the user waits.
func CouldHaveWorktree(project string) bool {
	folder, _ := reach.Last(project)
	return folder.Repository
}

// StartsInWorktree reports whether a new chat of the project gets a worktree if the user does not
// say where it works. That is so when the user wants one for every new chat and the project can
// have one. A chat that starts in a worktree of muxon stays there.
func StartsInWorktree(ctx context.Context, project string) (bool, error) {
	user, err := config.LoadUserConfig()
	if err != nil {
		return false, fmt.Errorf("muxon can't tell whether new sessions get a worktree, so this one does not: read config.toml: %w", err)
	}
	if !user.Worktree.Always || !CanHaveWorktree(project) {
		return false, nil
	}
	at, err := WorktreeOf(ctx, project)
	return err == nil && at == nil, err
}

func (w *Worktree) save(ctx context.Context) error {
	database, err := db.Open()
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return database.AddWorktree(ctx, db.Worktree{
		Folder: w.Folder, Root: w.Root, Project: w.Project, Branch: w.Branch, Commit: w.made.Commit, Trusted: w.trusted,
	})
}

// Discard removes a new worktree that no session has used. It keeps one that has something that
// was not there from the start, or that muxon can't check. It does nothing on nil.
func (w *Worktree) Discard(ctx context.Context) error {
	if w == nil || w.made == nil {
		return nil
	}
	untouched, err := w.made.Untouched(ctx)
	if err != nil {
		return fmt.Errorf("the worktree %s stays: %w", w.Root, err)
	}
	if !untouched {
		return nil
	}
	if err := w.made.Remove(ctx); err != nil {
		return fmt.Errorf("the worktree %s can't be removed: %w", w.Root, err)
	}
	w.made = nil
	database, err := db.Open()
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return database.RemoveWorktree(ctx, w.Folder)
}

// Describe says where the changes of the session go, and what the worktree lacks.
func (w *Worktree) Describe() string {
	text := fmt.Sprintf("This session works in a git worktree of its own, so the files of the project stay as they are. Its changes are on the branch %s in %s.", w.Branch, w.Folder)
	return strings.Join(append([]string{text}, w.Problems...), " ")
}

// trustedNow reports whether the worktree is trusted because its project is. It is false for nil.
func (w *Worktree) trustedNow() bool {
	return w != nil && w.trusted && security.IsTrustedRoot(w.Project)
}

// WorktreeOf returns the worktree that muxon made at folder, or nil if it made none there.
func WorktreeOf(ctx context.Context, folder string) (*Worktree, error) {
	if !inWorktrees(folder) {
		return nil, nil
	}
	database, err := db.Open()
	if err != nil {
		return nil, err
	}
	defer func() { _ = database.Close() }()
	saved, err := database.Worktree(ctx, folder)
	if errors.Is(err, db.ErrNoWorktree) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return fromSaved(saved), nil
}

func fromSaved(saved db.Worktree) *Worktree {
	return &Worktree{Project: saved.Project, Folder: saved.Folder, Root: saved.Root, Branch: saved.Branch, trusted: saved.Trusted, setUp: saved.SetUp}
}

// inWorktrees reports whether folder is where muxon puts worktrees.
func inWorktrees(folder string) bool {
	home, err := config.MuxonHome()
	if err != nil {
		return false
	}
	base, err := filepath.EvalSymlinks(filepath.Join(home, "worktrees"))
	if err != nil {
		return false
	}
	folder, err = filepath.EvalSymlinks(folder)
	if err != nil {
		return false
	}
	rel, err := filepath.Rel(base, folder)
	return err == nil && filepath.IsLocal(rel)
}

// LoadDotEnv is [config.LoadDotEnv]. A worktree of muxon without a file of its own gets the
// keys of its project, because git ignores the file and it was not copied. Nothing is read for
// the folder of a chat without a project, where the file would be one of the model or belong to
// what muxon's home folder is in.
func LoadDotEnv(ctx context.Context, folder string) error {
	if chatdir.Contains(folder) {
		return nil
	}
	file, err := config.LoadDotEnv(folder)
	if err != nil || file != "" {
		return err
	}
	w, err := WorktreeOf(ctx, folder)
	if err != nil {
		slog.Warn("could not find the project of the worktree, so its .env is not read", "folder", folder, "err", err)
		return nil
	}
	if w == nil {
		return nil
	}
	_, err = config.LoadDotEnv(w.Project)
	return err
}

// trustDiffers names what trust in a folder covers and is not the same in its worktree. Line
// ends don't count, because git can write others than the project has. The worktree may have
// fewer instructions and skills, but not fewer settings, because those can forbid something.
func trustDiffers(project, folder string) []string {
	var differs []string
	settings := func(root string) string {
		text, err := os.ReadFile(filepath.Join(root, "muxon.toml"))
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err.Error()
		}
		return string(text)
	}
	if !sameText(settings(project), settings(folder)) {
		differs = append(differs, "muxon.toml")
	}
	if !slices.Equal(checkOf(project), checkOf(folder)) {
		differs = append(differs, "the check command")
	}
	theirs, _ := contextengine.LoadProjectInstructions(project, true)
	here, _ := contextengine.LoadProjectInstructions(folder, true)
	none, _ := contextengine.LoadProjectInstructions("", true)
	if !sameText(here, theirs) && here != none {
		differs = append(differs, "the instructions for the model, such as AGENTS.md")
	}
	known, _ := skills.Load(project, true)
	user, _ := skills.Load(project, false)
	known = append(known, user...)
	found, _ := skills.Load(folder, true)
	for _, skill := range found {
		if !slices.ContainsFunc(known, func(k skills.Skill) bool {
			return k.Name == skill.Name && k.Description == skill.Description && sameText(k.Body, skill.Body)
		}) {
			differs = append(differs, "the skill "+skill.Name)
		}
	}
	return differs
}

// sameText compares texts without their line ends.
func sameText(a, b string) bool {
	return strings.ReplaceAll(a, "\r\n", "\n") == strings.ReplaceAll(b, "\r\n", "\n")
}

func checkOf(folder string) []string {
	settings, _ := config.LoadEffective(folder)
	argv, _ := verifier.Resolve(folder, verifier.ResolveOptions{ConfigCmd: settings.VerifyCommand})
	return argv
}

// WorktreeOpened is the first event of a session that works in a worktree.
type WorktreeOpened struct{ Worktree *Worktree }

// WorktreeSetup is sent before the setup command of a worktree runs and again, with Done set,
// after it. The command has its turn when the first goal starts, and again with the next goal
// if it failed.
type WorktreeSetup struct {
	Command string
	Done    bool
	// Error is empty if the command did its work. The goal goes on in any case.
	Error string
	// Output is the end of what the command wrote.
	Output string
}

func (WorktreeOpened) sessionEvent() {}
func (WorktreeSetup) sessionEvent()  {}

// Describe says how the command ended.
func (e WorktreeSetup) Describe() string {
	switch {
	case !e.Done:
		return "Preparing the worktree with " + e.Command
	case e.Error == "":
		return "Prepared the worktree with " + e.Command
	default:
		return fmt.Sprintf("The setup command of the worktree failed: %s (%s). It runs again with the next goal", e.Command, e.Error)
	}
}

// Worktree returns the worktree that the session works in, or nil if it works in the project.
func (s *Session) Worktree() *Worktree { return s.opt.Worktree }

// Project is the folder of the project that lists the session. It is [Session.Workspace] unless
// the session works in a worktree, or has no project and is listed for [NoProjectFolder]. No project lists an incognito chat.
func (s *Session) Project() string {
	if s.Incognito() {
		return s.opt.Workspace
	}
	if s.opt.NoProject != nil {
		return filepath.Dir(s.opt.Workspace)
	}
	if s.opt.Worktree != nil {
		return s.opt.Worktree.Project
	}
	return s.opt.Workspace
}

// KeepFolder keeps [Session.Close] from removing the worktree, or the folder of a chat without a
// project, if no goal ran in it. That of an incognito chat never stays. It is for an interface that uses the folder for something else,
// such as a terminal.
func (s *Session) KeepFolder() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.keepFolder = true
}

// claimWorktree claims a session that is in a worktree from the start, so that nobody deletes the
// worktree before the first goal.
func (s *Session) claimWorktree() {
	if s.opt.Worktree == nil || s.claim != nil {
		return
	}
	claim, err := claims.Open(s.opt.Workspace, s.opt.ID)
	if err != nil {
		slog.Warn("the worktree of a session is not claimed", "session", s.opt.ID, "err", err)
		return
	}
	s.claim = claim
}

// discardFolder removes the folder that muxon made for a session that ends without a goal, or for
// an incognito chat.
func (s *Session) discardFolder() {
	if s.Incognito() {
		err := s.opt.NoProject.Discard(context.Background())
		s.mu.Lock()
		s.left = err
		s.mu.Unlock()
		if err != nil {
			slog.Warn("something of an incognito chat is left until muxon starts again")
		}
		return
	}
	s.mu.Lock()
	unused := s.goals == 0 && s.opt.Past == nil && !s.keepFolder
	s.mu.Unlock()
	if !unused {
		return
	}
	if err := s.opt.Worktree.Discard(context.Background()); err != nil {
		slog.Warn("an unused worktree is left", "err", err)
	}
	if err := s.opt.NoProject.Discard(context.Background()); err != nil {
		slog.Warn("an unused folder of a chat is left", "err", err)
	}
}

// setUpWorktree runs the setup command of the project in a worktree in which it did not succeed
// yet. The result is a note for the model when it fails.
func (s *Session) setUpWorktree(ctx context.Context) (note *provider.Message) {
	w := s.opt.Worktree
	if w == nil || w.setUp {
		return nil
	}
	settings, err := config.LoadEffective(w.Folder)
	argv := verifier.SplitCommand(settings.WorktreeSetup)
	if err != nil || len(argv) == 0 {
		return nil
	}
	limit := cmp.Or(settings.WorktreeTimeout, setupTimeout)
	release, err := s.takeTurn(ctx, argv, limit)
	if err != nil {
		return nil
	}
	defer release()
	state := WorktreeSetup{Command: settings.WorktreeSetup}
	s.emit(state)
	limited, cancel := context.WithTimeout(ctx, limit)
	defer cancel()
	output := subproc.NewTail(setupOutput)
	code, err := subproc.RunTo(limited, argv, subproc.Options{Dir: w.Folder, Env: []string{projectEnv + "=" + w.Project}, Output: output, Yield: true})
	state.Done, state.Output = true, strings.TrimSpace(subproc.PlainText(output.String()))
	switch {
	case ctx.Err() != nil:
		state.Error = "stopped"
	case errors.Is(err, context.DeadlineExceeded):
		state.Error = fmt.Sprintf("not done after %s", limit)
	case err != nil:
		state.Error = err.Error()
	case code != 0:
		state.Error = fmt.Sprintf("exit code %d", code)
	}
	s.emit(state)
	if state.Error == "" {
		w.setUp = true
		if err := saveSetUp(ctx, w.Folder); err != nil {
			slog.Warn("the setup command will run again in this worktree", "err", err)
		}
		return nil
	}
	return &provider.Message{Role: "user", Content: "[harness] " + state.Describe() + ". The project may lack what it installs, such as dependencies. The end of its output:\n" + state.Output}
}

func saveSetUp(ctx context.Context, folder string) error {
	database, err := db.Open()
	if err != nil {
		return err
	}
	defer func() { _ = database.Close() }()
	return database.SetWorktreeUp(ctx, folder)
}

// SavedSession says where a saved session works.
type SavedSession struct {
	ID        string
	Workspace string
	// Worktree is nil if the session works in the project itself.
	Worktree *Worktree
	// NoProject is set if the session is a chat without a project.
	NoProject *ChatFolder
}

// FindSession finds a saved session of a project, also one that works in a worktree, or a chat
// without a project if project is [NoProjectFolder]. An empty id means the newest one. A session that muxon does not know is looked for in the folder itself,
// so that [LoadPast] can say what is wrong with it.
func FindSession(ctx context.Context, project, id string) (SavedSession, error) {
	database, err := db.Open()
	if err != nil {
		return SavedSession{}, err
	}
	defer func() { _ = database.Close() }()
	if IsNoProject(project) {
		return findChat(ctx, database, project, id)
	}
	if id == "" {
		return newestIn(ctx, database, project)
	}
	folder, err := database.SessionFolder(ctx, project, id)
	if err != nil && !errors.Is(err, db.ErrNoSession) {
		return SavedSession{}, err
	}
	saved, err := database.Worktree(ctx, cmp.Or(folder, project))
	if errors.Is(err, db.ErrNoWorktree) {
		return SavedSession{ID: id, Workspace: project}, nil
	}
	if err != nil {
		return SavedSession{}, err
	}
	return savedIn(project, id, saved)
}

func newestIn(ctx context.Context, database *db.DB, project string) (SavedSession, error) {
	newest, missing := newestSession(project)
	found := SavedSession{ID: newest, Workspace: project}
	if own, err := database.Worktree(ctx, project); err == nil && newest != "" {
		return savedIn(project, newest, own)
	}
	worktrees, err := database.Worktrees(ctx, project)
	if err != nil {
		return SavedSession{}, err
	}
	for _, w := range worktrees {
		if id, err := newestSession(w.Folder); err == nil && id > found.ID {
			found, err = savedIn(project, id, w)
			if err != nil {
				return SavedSession{}, err
			}
		}
	}
	if found.ID == "" {
		return SavedSession{}, missing
	}
	return found, nil
}

// savedIn returns a session that works in a worktree. The project keeps the name by which the
// user opened it.
func savedIn(opened, id string, saved db.Worktree) (SavedSession, error) {
	w := fromSaved(saved)
	if _, err := os.Stat(w.Folder); err != nil {
		return SavedSession{}, fmt.Errorf("the worktree of the session can't be opened. If its branch %s is still there, it has what was committed: %w", w.Branch, err)
	}
	if !sameFolder(opened, w.Folder) {
		w.Project = opened
	}
	return SavedSession{ID: id, Workspace: w.Folder, Worktree: w}, nil
}

func sameFolder(a, b string) bool {
	infoA, errA := os.Stat(a)
	infoB, errB := os.Stat(b)
	return errA == nil && errB == nil && os.SameFile(infoA, infoB)
}

// findChat is [FindSession] for a chat without a project.
func findChat(ctx context.Context, database *db.DB, root, id string) (SavedSession, error) {
	if id == "" {
		for _, archived := range []bool{false, true} {
			newest, err := database.Sessions(ctx, db.SessionQuery{Workspace: root, Archived: archived, Limit: 1})
			if err != nil {
				return SavedSession{}, err
			}
			if len(newest) > 0 {
				id = newest[0].SessionID
				break
			}
		}
		if id == "" {
			return SavedSession{}, errors.New("no chat without a project is saved")
		}
	}
	folder, err := database.SessionFolder(ctx, root, id)
	if errors.Is(err, db.ErrNoSession) {
		return SavedSession{}, fmt.Errorf("no chat without a project has the id %q", id)
	}
	if err != nil {
		return SavedSession{}, err
	}
	at, err := chatFolderAt(ctx, database, folder)
	if err != nil {
		return SavedSession{}, err
	}
	if at == nil {
		return SavedSession{}, fmt.Errorf("muxon did not make the folder %s of this chat", folder)
	}
	return SavedSession{ID: id, Workspace: at.Folder, NoProject: at}, nil
}

// workspaceOf returns the folder in which a session of a project works.
func workspaceOf(ctx context.Context, database *db.DB, project, id string) (string, error) {
	folder, err := database.SessionFolder(ctx, project, id)
	if err != nil {
		return "", err
	}
	if chat, err := database.IsChatFolder(ctx, folder); err != nil || chat {
		return folder, err
	}
	if _, err := database.Worktree(ctx, folder); errors.Is(err, db.ErrNoWorktree) {
		return project, nil
	}
	return folder, nil
}
