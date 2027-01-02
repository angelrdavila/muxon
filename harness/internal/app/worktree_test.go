package app

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/angelrdavila/muxon/harness/internal/claims"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/db"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/git"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/session"
)

func inGit(t *testing.T, folder string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-c", "user.name=Zorp", "-c", "user.email=zorp@example.com", "-c", "core.autocrlf=false"}, args...)...)
	cmd.Dir = folder
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func put(t *testing.T, folder, name, content string) {
	t.Helper()
	path := filepath.Join(folder, filepath.FromSlash(name))
	if err := errors.Join(os.MkdirAll(filepath.Dir(path), 0o755), os.WriteFile(path, []byte(content), 0o600)); err != nil {
		t.Fatal(err)
	}
}

// gitProject returns a repository with these files committed, that the user trusts.
func gitProject(t *testing.T, files map[string]string) string {
	t.Helper()
	folder := filepath.Join(t.TempDir(), "zorp")
	put(t, folder, "a.zz", "one\n")
	put(t, folder, ".gitignore", ".env\n.muxon/sessions/\n.muxon/shadow/\n")
	for name, content := range files {
		put(t, folder, name, content)
	}
	inGit(t, folder, "init", "-q", "-b", "main")
	inGit(t, folder, "config", "core.autocrlf", "false")
	inGit(t, folder, "add", "-A")
	inGit(t, folder, "commit", "-q", "-m", "x")
	if err := TrustProject(folder); err != nil {
		t.Fatal(err)
	}
	return folder
}

func newWorktree(t *testing.T, opt WorktreeOptions) *Worktree {
	t.Helper()
	w, err := NewWorktree(t.Context(), opt)
	if err != nil {
		t.Fatal(err)
	}
	return w
}

func openIn(t *testing.T, opt OpenOptions) *Session {
	t.Helper()
	s, _, err := Open(opt)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(s.Close)
	return s
}

func answer(text string) provider.Provider {
	return scripted.New([]provider.Response{{Text: text}})
}

func TestWorktreeWhileTheProjectIsBusy(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	first := openIn(t, OpenOptions{Workspace: project})
	busy(t, first, "Paint it blue")
	put(t, project, "a.zz", "half done\n")

	second := openIn(t, OpenOptions{Workspace: project})
	err := send(t, second, "Paint it red", answer("Red."))
	if _, ok := errors.AsType[*claims.BusyError](err); !ok || !strings.Contains(err.Error(), "worktree") {
		t.Fatalf("Send() in the project = %v, want a BusyError that names the worktree", err)
	}

	w := newWorktree(t, WorktreeOptions{Project: project, Uncommitted: true})
	third := openIn(t, OpenOptions{Workspace: project, Worktree: w})
	if third.Workspace() != w.Folder || third.Project() != project || third.Worktree() != w || !third.Trusted() {
		t.Fatalf("the session works in %s for %s, trusted %t", third.Workspace(), third.Project(), third.Trusted())
	}
	snapshot, _ := third.Subscribe(func(Event) {})
	if len(snapshot.Events) != 1 || !strings.Contains(snapshot.Events[0].(WorktreeOpened).Worktree.Describe(), w.Branch) {
		t.Errorf("the session starts with %+v", snapshot.Events)
	}
	events := watch(t, third)
	edit := toolCall(t, "write", map[string]string{"path": "red.zz", "content": "red"})
	if err := send(t, third, "Paint it red", scripted.New([]provider.Response{edit, {Text: "Red."}})); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if !first.Running() || !exists(t, filepath.Join(w.Folder, "red.zz")) || exists(t, filepath.Join(project, "red.zz")) {
		t.Errorf("running %t, the file is in the worktree: %t", first.Running(), exists(t, filepath.Join(w.Folder, "red.zz")))
	}
	if got, err := os.ReadFile(filepath.Join(w.Folder, "a.zz")); err != nil || string(got) != "half done\n" {
		t.Errorf("a.zz in the worktree = %q, %v", got, err)
	}
	third.Close()
	if !exists(t, w.Folder) {
		t.Error("the worktree of a session with a goal was removed")
	}
}

func TestHistoryOfAWorktree(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	first := chatIn(t, project, "in the project")
	for session.NewID()[:16] == first.ID()[:16] {
		time.Sleep(50 * time.Millisecond)
	}
	w := newWorktree(t, WorktreeOptions{Project: project})
	s := openIn(t, OpenOptions{Workspace: project, Worktree: w})
	events := watch(t, s)
	if err := send(t, s, "in the worktree", answer("Yes.")); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	if err := s.Clear(); err != nil {
		t.Fatal(err)
	}
	if len(s.events) != 1 {
		t.Errorf("after Clear() there are the events %+v", s.events)
	}
	if err := s.Send("again in the worktree"); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	s.Close()

	list := sessionsOf(t, SessionFilter{Workspace: project})
	if got := titles(list); !slices.Equal(got, []string{"again in the worktree", "in the project"}) {
		t.Fatalf("sessions = %q", got)
	}
	if !sameFolder(list.Sessions[0].Folder, w.Folder) || list.Sessions[0].Branch != w.Branch || list.Sessions[1].Folder != "" {
		t.Errorf("sessions = %+v", list.Sessions)
	}
	for _, from := range []string{project, w.Folder} {
		for _, id := range []string{"", s.ID()} {
			found, err := FindSession(t.Context(), from, id)
			if err != nil || found.ID != s.ID() || !sameFolder(found.Workspace, w.Folder) || found.Worktree == nil || !sameFolder(found.Worktree.Project, project) {
				t.Errorf("FindSession(%s, %q) = %+v, %v", from, id, found, err)
			}
		}
	}
	again := openIn(t, OpenOptions{Workspace: project, ID: s.ID()})
	if !sameFolder(again.Workspace(), w.Folder) || again.Project() != project || !again.Trusted() || len(again.History()) == 0 {
		t.Errorf("the session opens in %s for %s, trusted %t, with %d messages", again.Workspace(), again.Project(), again.Trusted(), len(again.History()))
	}
	again.Close()

	if err := Archive(t.Context(), project, s.ID()); err != nil {
		t.Fatal(err)
	}
	if list := sessionsOf(t, SessionFilter{Workspace: project}); list.Archived != 1 || len(list.Sessions) != 1 {
		t.Errorf("after Archive(), the list is %+v", list)
	}
	if err := errors.Join(Restore(t.Context(), project, s.ID()), Delete(t.Context(), project, s.ID())); err != nil {
		t.Fatal(err)
	}
	if !exists(t, filepath.Join(w.Folder, "a.zz")) || inGit(t, project, "branch", "--list", "--format=%(refname:short)", w.Branch) != w.Branch {
		t.Error("the worktree is gone with its session")
	}
	if err := Delete(t.Context(), project, s.ID()); !errors.Is(err, db.ErrNoSession) {
		t.Errorf("the second Delete() = %v", err)
	}
}

func TestWorktreeThatIsGone(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	w := newWorktree(t, WorktreeOptions{Project: project})
	chat := openIn(t, OpenOptions{Workspace: project, Worktree: w})
	events := watch(t, chat)
	if err := send(t, chat, "one", answer("Yes.")); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	chat.Close()
	inGit(t, project, "worktree", "remove", "--force", w.Root)
	if _, _, err := Open(OpenOptions{Workspace: project, ID: chat.ID()}); err == nil || !strings.Contains(err.Error(), w.Branch) {
		t.Errorf("Open() = %v, want an error with the branch %s", err, w.Branch)
	}
	if err := Archive(t.Context(), project, chat.ID()); err != nil {
		t.Error(err)
	}
	if _, ok := errors.AsType[*LeftError](Delete(t.Context(), project, chat.ID())); !ok {
		t.Error("Delete() does not say that the folder is gone")
	}
	if err := DeleteWithoutFiles(t.Context(), project, chat.ID()); err != nil {
		t.Error(err)
	}
}

func TestUnusedWorktreeIsRemoved(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := gitProject(t, nil)
	branches := func() string { return inGit(t, project, "branch", "--format=%(refname:short)") }
	open := func() *Session {
		return openIn(t, OpenOptions{Workspace: project, Worktree: newWorktree(t, WorktreeOptions{Project: project})})
	}
	unused := open()
	unused.Close()
	if exists(t, unused.Workspace()) || branches() != "main" {
		t.Errorf("the folder is there: %t, the branches are %q", exists(t, unused.Workspace()), branches())
	}
	if w, err := WorktreeOf(t.Context(), unused.Workspace()); w != nil || err != nil {
		t.Errorf("WorktreeOf() = %+v, %v", w, err)
	}
	kept, edited := open(), open()
	kept.KeepWorktree()
	put(t, edited.Workspace(), "mine.zz", "mine")
	kept.Close()
	edited.Close()
	if !exists(t, kept.Workspace()) || !exists(t, filepath.Join(edited.Workspace(), "mine.zz")) {
		t.Error("a worktree that was used for something was removed")
	}

	t.Setenv("MUXON_MODELS_FILE", filepath.Join(project, "a.zz"))
	put(t, os.Getenv("MUXON_HOME"), "models.yaml", ": not yaml [")
	w := newWorktree(t, WorktreeOptions{Project: project})
	chat, _, err := Open(OpenOptions{Workspace: project, Worktree: w})
	if err != nil && exists(t, w.Folder) {
		t.Errorf("after %v, the worktree is left", err)
	}
	if err == nil {
		chat.Close()
	}
}

func TestWorktreeNeedsARepositoryAndTrust(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	plain := t.TempDir()
	if err := TrustProject(plain); err != nil {
		t.Fatal(err)
	}
	if _, err := NewWorktree(t.Context(), WorktreeOptions{Project: plain}); !errors.Is(err, git.ErrNoRepository) {
		t.Errorf("NewWorktree() in a plain folder = %v", err)
	}
	distrust(t, project)
	if _, err := NewWorktree(t.Context(), WorktreeOptions{Project: project}); !errors.Is(err, ErrUntrusted) {
		t.Errorf("NewWorktree() without trust = %v", err)
	}
	w := newWorktree(t, WorktreeOptions{Project: project, Trusted: true})
	if s := openIn(t, OpenOptions{Workspace: project, Worktree: w, Trusted: true}); !s.Trusted() {
		t.Error("trust for now does not hold in the worktree")
	}
}

func distrust(t *testing.T, folder string) {
	t.Helper()
	if err := security.UpdateTrust(func(s *security.TrustStore) { s.RemoveRoot(folder) }); err != nil {
		t.Fatal(err)
	}
}

func TestTrustInAWorktree(t *testing.T) {
	t.Parallel()
	const skill = "---\nname: zorp\ndescription: Zorp it\n---\n"
	files := map[string]string{"muxon.toml": "[verify]\ncommand = \"zorp check\"\n", "AGENTS.md": "Be kind.", ".muxon/skills/zorp/SKILL.md": skill + "Zorp."}
	for name, test := range map[string]struct {
		change      func(project string)
		uncommitted bool
		differs     string
	}{
		"the same": {change: func(string) {}},
		"other line ends": {change: func(p string) {
			inGit(t, p, "config", "core.autocrlf", "true")
			inGit(t, p, "config", "core.eol", "crlf")
		}},
		"another file":             {change: func(p string) { put(t, p, "a.zz", "two") }},
		"settings":                 {change: func(p string) { put(t, p, "muxon.toml", "") }, differs: "muxon.toml"},
		"settings that came along": {change: func(p string) { put(t, p, "muxon.toml", "") }, uncommitted: true},
		"a check without settings": {change: func(p string) { _ = os.Remove(filepath.Join(p, "muxon.toml")) }, differs: "the check command"},
		"instructions":             {change: func(p string) { put(t, p, "AGENTS.md", "Be quick.") }, differs: "AGENTS.md"},
		"a skill":                  {change: func(p string) { put(t, p, ".muxon/skills/zorp/SKILL.md", skill+"Zorp twice.") }, differs: "the skill zorp"},
		"a skill that is not there": {change: func(p string) {
			put(t, p, ".muxon/skills/more/SKILL.md", strings.ReplaceAll(skill, "zorp", "more")+"More.")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			project := gitProject(t, files)
			test.change(project)
			w := newWorktree(t, WorktreeOptions{Project: project, Uncommitted: test.uncommitted})
			s := openIn(t, OpenOptions{Workspace: project, Worktree: w, Trusted: true})
			if s.Trusted() != (test.differs == "") {
				t.Errorf("Trusted() = %t", s.Trusted())
			}
			if notice := s.TrustNotice(); !strings.Contains(notice, test.differs) || test.differs == "" && notice != TrustNotice {
				t.Errorf("TrustNotice() = %q", notice)
			}
			connect(t, s, answer("Yes."))
			if err := s.Send("go"); errors.Is(err, ErrUntrusted) != (test.differs != "") {
				t.Errorf("Send() = %v", err)
			}
		})
	}
}

func TestTrustInAWorktreeEndsWithThatInTheProject(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	w := newWorktree(t, WorktreeOptions{Project: project})
	s := openIn(t, OpenOptions{Workspace: project, Worktree: w})
	events := watch(t, s)
	if err := send(t, s, "one", answer("Yes.")); err != nil {
		t.Fatal(err)
	}
	finished(t, events)
	s.Close()
	distrust(t, project)
	if again := openIn(t, OpenOptions{Workspace: project, ID: s.ID()}); again.Trusted() {
		t.Error("the worktree is still trusted")
	}
}

// setupProject has this test program as its setup command.
func setupProject(t *testing.T, how, more string) string {
	t.Helper()
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return gitProject(t, map[string]string{"muxon.toml": fmt.Sprintf("[worktree]\nsetup = '\"%s\" %s'\n%s", program, how, more)})
}

// setups returns the ends of the setup commands in events.
func setups(events []Event) []WorktreeSetup {
	var out []WorktreeSetup
	for _, ev := range events {
		if setup, ok := ev.(WorktreeSetup); ok && setup.Done {
			out = append(out, setup)
		}
	}
	return out
}

func TestSetupRunsOnce(t *testing.T) {
	t.Parallel()
	project := setupProject(t, "work", "")
	w := newWorktree(t, WorktreeOptions{Project: project})
	s := openIn(t, OpenOptions{Workspace: project, Worktree: w})
	if exists(t, filepath.Join(w.Folder, "prepared")) {
		t.Error("the command ran before the first goal")
	}
	events := watch(t, s)
	connect(t, s, scripted.New([]provider.Response{{Text: "Yes."}, {Text: "Yes."}}))
	for _, want := range []int{1, 0} {
		if err := s.Send("go"); err != nil {
			t.Fatal(err)
		}
		if got := setups(until(t, events, isKind[GoalFinished])); len(got) != want || want == 1 && got[0].Error != "" {
			t.Errorf("setups = %+v, want %d", got, want)
		}
	}
	if got, err := os.ReadFile(filepath.Join(w.Folder, "prepared")); err != nil || string(got) != project {
		t.Errorf("the command got the project %q, %v", got, err)
	}
	s.Close()
	again := openIn(t, OpenOptions{Workspace: project, ID: s.ID()})
	events = watch(t, again)
	if err := send(t, again, "more", answer("Yes.")); err != nil {
		t.Fatal(err)
	}
	if got := setups(until(t, events, isKind[GoalFinished])); len(got) != 0 {
		t.Errorf("in the session that was opened again, the setups are %+v", got)
	}
}

func TestSetupThatFails(t *testing.T) {
	t.Parallel()
	project := setupProject(t, "fail", "")
	w := newWorktree(t, WorktreeOptions{Project: project})
	s := openIn(t, OpenOptions{Workspace: project, Worktree: w})
	events := watch(t, s)
	connect(t, s, scripted.New([]provider.Response{{Text: "Yes."}, {Text: "Yes."}}))
	if err := s.Send("go"); err != nil {
		t.Fatal(err)
	}
	seen := until(t, events, isKind[GoalFinished])
	got := setups(seen)
	if len(got) != 1 || got[0].Error != "exit code 7" || got[0].Output != "setting up fail" || seen[len(seen)-1].(GoalFinished).Outcome.State != director.StateDone {
		t.Errorf("setups = %+v, the goal ended with %+v", got, seen[len(seen)-1])
	}
	if !slices.ContainsFunc(s.History(), func(m provider.Message) bool { return strings.Contains(m.Content, "setting up fail") }) {
		t.Error("the model does not know about it")
	}
	put(t, w.Folder, "repaired", "")
	if err := s.Send("again"); err != nil {
		t.Fatal(err)
	}
	if got := setups(until(t, events, isKind[GoalFinished])); len(got) != 1 || got[0].Error != "" {
		t.Errorf("the second time, setups = %+v", got)
	}
}

func TestSetupThatHangs(t *testing.T) {
	t.Parallel()
	for name, more := range map[string]string{"stopped": "", "not done after 1s": "timeout = \"1s\"\n"} {
		t.Run(name, func(t *testing.T) {
			project := setupProject(t, "hang", more)
			s := openIn(t, OpenOptions{Workspace: project, Worktree: newWorktree(t, WorktreeOptions{Project: project})})
			events := watch(t, s)
			if err := send(t, s, "go", answer("Yes.")); err != nil {
				t.Fatal(err)
			}
			until(t, events, isKind[WorktreeSetup])
			if more == "" {
				s.Cancel()
			}
			seen := until(t, events, isKind[GoalFinished])
			if got := setups(seen); len(got) != 1 || got[0].Error != name {
				t.Errorf("setups = %+v", got)
			}
			if out := seen[len(seen)-1].(GoalFinished).Outcome; (out.State == director.StateCancelled) != (more == "") {
				t.Errorf("the goal ended with %+v", out)
			}
		})
	}
}

func TestNoSetupInTheProject(t *testing.T) {
	t.Parallel()
	project := setupProject(t, "work", "")
	s := openIn(t, OpenOptions{Workspace: project})
	events := watch(t, s)
	if err := send(t, s, "go", answer("Yes.")); err != nil {
		t.Fatal(err)
	}
	if got := setups(until(t, events, isKind[GoalFinished])); len(got) != 0 {
		t.Errorf("setups = %+v", got)
	}
}

func TestDotEnvOfAWorktree(t *testing.T) {
	const name = "ZORP_WORKTREE_KEY"
	project := gitProject(t, nil)
	put(t, project, ".env", name+"=project\n")
	w := newWorktree(t, WorktreeOptions{Project: project, Uncommitted: true})
	if exists(t, filepath.Join(w.Folder, ".env")) {
		t.Error("the worktree has a copy of .env")
	}
	for _, want := range []string{"project", "own"} {
		t.Setenv(name, "")
		if err := errors.Join(os.Unsetenv(name), LoadDotEnv(t.Context(), w.Folder)); err != nil {
			t.Fatal(err)
		}
		if got := os.Getenv(name); got != want {
			t.Errorf("the key is %q, want %q", got, want)
		}
		put(t, w.Folder, ".env", name+"=own\n")
	}
}

func TestWorktreeOfAWorktree(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	first := newWorktree(t, WorktreeOptions{Project: project})
	put(t, first.Folder, "a.zz", "two\n")
	second := newWorktree(t, WorktreeOptions{Project: first.Folder, Uncommitted: true})
	if !sameFolder(second.Project, project) || !second.trusted {
		t.Errorf("NewWorktree() = %+v", second)
	}
	if got, err := os.ReadFile(filepath.Join(second.Folder, "a.zz")); string(got) != "two\n" {
		t.Errorf("a.zz = %q, %v", got, err)
	}
}

func TestStartsInWorktree(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	project := gitProject(t, nil)
	plain := t.TempDir()
	starts := func(folder string) bool {
		t.Helper()
		found, err := StartsInWorktree(t.Context(), folder)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	if starts(project) {
		t.Error("without the setting, a session starts in a worktree")
	}
	if err := config.SetAlwaysWorktree(true); err != nil {
		t.Fatal(err)
	}
	w := newWorktree(t, WorktreeOptions{Project: project})
	if !starts(project) || starts(plain) || starts(w.Folder) {
		t.Errorf("with the setting, a session starts in a worktree of a project: %t, of a folder without git: %t, of a worktree: %t", starts(project), starts(plain), starts(w.Folder))
	}
	if settings, err := LoadSettings(); err != nil || !settings.AlwaysWorktree {
		t.Errorf("LoadSettings() = %t, %v", settings.AlwaysWorktree, err)
	}

	home, err := config.MuxonHome()
	if err != nil {
		t.Fatal(err)
	}
	put(t, home, "config.toml", "[worktree\n")
	if found, err := StartsInWorktree(t.Context(), project); found || err == nil || !strings.Contains(err.Error(), "config.toml") {
		t.Errorf("with a broken file, StartsInWorktree() = %t, %v", found, err)
	}
	if settings, err := LoadSettings(); err == nil || len(settings.Providers) == 0 {
		t.Errorf("with a broken file, LoadSettings() has %d providers, %v", len(settings.Providers), err)
	}
}

func TestAWorktreeGoesOnFromASession(t *testing.T) {
	t.Parallel()
	for name, test := range map[string]struct {
		toml       string
		auto, want bool
	}{
		"auto mode on":             {"", true, true},
		"auto mode off":            {"", false, false},
		"auto mode is not allowed": {"[security]\nmax_permission = \"edit\"\n", true, false},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			project := gitProject(t, map[string]string{"muxon.toml": test.toml})
			if err := os.Remove(filepath.Join(project, "muxon.toml")); err != nil {
				t.Fatal(err)
			}
			from := openIn(t, OpenOptions{Workspace: project})
			model := answer("Yes.")
			connect(t, from, model)
			if err := errors.Join(from.SetAuto(test.auto), from.Ready()); err != nil {
				t.Fatal(err)
			}
			w := newWorktree(t, WorktreeOptions{Project: project})
			s, start, err := Open(OpenOptions{Workspace: project, Worktree: w, From: from})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(s.Close)
			if s.Connection().Provider != model || start.Reconnect != "" || start.Hint != "" || s.Auto() != test.want {
				t.Errorf("the session has the model: %t, auto mode: %t, start %+v", s.Connection().Provider == model, s.Auto(), start)
			}
		})
	}
}

func TestReadyWithoutTrust(t *testing.T) {
	t.Parallel()
	project := gitProject(t, nil)
	distrust(t, project)
	s := openIn(t, OpenOptions{Workspace: project})
	connect(t, s, answer("Yes."))
	if err := s.Ready(); !errors.Is(err, ErrUntrusted) {
		t.Errorf("Ready() = %v", err)
	}
}
