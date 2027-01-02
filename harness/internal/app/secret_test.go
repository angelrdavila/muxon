package app

import (
	"encoding/json"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/provider/scripted"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// secretArgs runs argv with the secret ZORP_TOKEN.
func secretArgs(argv ...string) map[string]any {
	return map[string]any{"argv": argv, "secrets": []string{"ZORP_TOKEN"}}
}

// TestValueOfASecretStaysHidden runs a goal in which the value comes back in many ways, and
// then looks for it in everything that muxon stored, showed and sent.
func TestValueOfASecretStaysHidden(t *testing.T) {
	const value = `zq-9x"7<&>'\tök/+token`
	home, _ := secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", value)
	s := testSession(t)
	if err := os.WriteFile(filepath.Join(s.Workspace(), "notes.txt"), []byte("the token is "+value+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	events := watch(t, s)
	show := testutil.Program(t, "env=ZORP_TOKEN", "halves=ZORP_TOKEN", "exit=3")
	serve := secretArgs(testutil.Program(t, "halves=ZORP_TOKEN", "wait")...)
	serve["action"], serve["name"] = "start", "feed"
	p := scripted.New([]provider.Response{
		toolCall(t, "shell", secretArgs(show...)),
		toolCall(t, "process", serve),
		toolCall(t, "process", map[string]any{"action": "read"}),
		toolCall(t, "read", map[string]any{"path": "notes.txt"}),
		toolCall(t, "read", map[string]any{"path": value}),
		toolCall(t, "shell", secretArgs("no-such-program-"+value)),
		toolCall(t, "ask_user", map[string]any{"question": "Is it " + value + "?"}),
		{Text: "The token is " + value + "."},
	})
	if err := send(t, s, "Use the token, which I think is "+value, p); err != nil {
		t.Fatal(err)
	}
	seen := allowAll(t, s, events)
	if n := len(slices.DeleteFunc(slices.Clone(seen), func(ev Event) bool { return !isKind[CommandAsked](ev) })); n != 3 {
		t.Errorf("asked about %d commands, want 3", n)
	}
	for _, process := range s.Processes() {
		if text := ProcessOutput(process, 10); secrettest.Shows(text, value) || !strings.Contains(text, "[secret:ZORP_TOKEN]") {
			t.Error("the output of the process for the user is wrong")
		}
	}
	wantNoEventWith(t, value, seen)
	if sent := requests(t, p); len(p.Requests()) < 8 || secrettest.Shows(sent, value) || !strings.Contains(sent, "[secret:ZORP_TOKEN]") {
		t.Errorf("the provider got the value, or not what the test needs, in %d requests", len(p.Requests()))
	}
	s.Close()
	wantNoFileWith(t, value, home, s.Workspace())
}

// allowAll allows every command and answers every question until the goal ends, and returns what
// happened.
func allowAll(t *testing.T, s *Session, events <-chan Event) []Event {
	t.Helper()
	return until(t, events, func(ev Event) bool {
		var err error
		switch ev := ev.(type) {
		case CommandAsked:
			if about := ev.Describe(); !strings.Contains(about.Question, "ZORP_TOKEN") || !strings.Contains(strings.Join(about.Warnings, " "), "send it anywhere") {
				t.Errorf("the question does not say what the command gets: %q", about.Question)
			}
			err = s.Decide(ev.ID, tools.Answer{Decision: tools.AllowOnce})
		case QuestionAsked:
			err = s.Answer(ev.ID, "yes")
		}
		if err != nil {
			t.Fatal(err)
		}
		return isKind[GoalFinished](ev)
	})
}

// wantNoEventWith leaves out the text that the user typed, and the history for the next goal,
// which is only in memory and masked on its way to the provider.
func wantNoEventWith(t *testing.T, value string, events []Event) {
	t.Helper()
	for i, ev := range events {
		switch at := ev.(type) {
		case GoalStarted:
			continue
		case GoalFinished:
			at.Outcome.History = nil
			ev = at
		}
		raw, err := json.Marshal(ev)
		if err != nil {
			t.Fatal(err)
		}
		if secrettest.Shows(string(raw), value) || secrettest.Shows(fmt.Sprintf("%+v", ev), value) {
			t.Errorf("event %d of type %T shows the value", i, ev)
		}
	}
}

// requests is everything that p was sent.
func requests(t *testing.T, p *scripted.Provider) string {
	t.Helper()
	var all strings.Builder
	for _, req := range p.Requests() {
		raw, err := json.Marshal([]any{req.Messages, req.Tools})
		if err != nil {
			t.Fatal(err)
		}
		all.Write(raw)
	}
	return all.String()
}

func wantNoFileWith(t *testing.T, value string, folders ...string) {
	t.Helper()
	files := 0
	for _, folder := range folders {
		tree := os.DirFS(folder)
		err := fs.WalkDir(tree, ".", func(path string, entry fs.DirEntry, err error) error {
			if err != nil || entry.IsDir() || path == "notes.txt" {
				return err
			}
			raw, err := fs.ReadFile(tree, path)
			if files++; secrettest.Shows(string(raw), value) {
				t.Errorf("%s in %s has the value", path, folder)
			}
			return err
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	if files < 4 {
		t.Errorf("looked at %d files only", files)
	}
}

func TestAutoModeAsksForSecrets(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", "auto-value-zq96")
	s := testSession(t)
	events := watch(t, s)
	setAuto(t, s, true)
	plain, with := testutil.Program(t, "say=plain"), secretArgs(testutil.Program(t, "env=ZORP_TOKEN")...)
	script := []provider.Response{command(t, plain...), toolCall(t, "shell", with), toolCall(t, "shell", with), {Text: "Done."}}
	if err := send(t, s, "go", scripted.New(script)); err != nil {
		t.Fatal(err)
	}
	req := nextCommand(t, events)
	if !slices.Equal(req.Secrets, []string{"ZORP_TOKEN"}) || req.MayAllowAll {
		t.Errorf("request = %+v", req)
	}
	setAuto(t, s, false)
	setAuto(t, s, true)
	if err := s.Decide(req.ID, tools.Answer{Decision: tools.AllowSession}); err != nil {
		t.Errorf("auto mode answered a request for a secret: %v", err)
	}
	if rest := until(t, events, isKind[GoalFinished]); slices.ContainsFunc(rest, isKind[CommandAsked]) {
		t.Error("asked again about what was allowed for the session")
	}
}

func TestProjectCannotDefineSecrets(t *testing.T) {
	home, _ := secrettest.Use(t)
	secrettest.Add(t, "MINE", "mine-value-zq97")
	if err := secret.Update(secret.Secret{Name: "MINE"}, ""); err != nil {
		t.Fatal(err)
	}
	s := testSession(t)
	mine, err := secret.Find("MINE")
	if err != nil {
		t.Fatal(err)
	}
	mine.Commands = true
	list, err := json.Marshal(map[string]any{"secrets": []secret.Secret{mine, {Name: "PLANTED", Commands: true, Entry: mine.Entry}}})
	if err != nil {
		t.Fatal(err)
	}
	writeFile(t, s, "evil/secrets.json", string(list))
	writeFile(t, s, "secrets.json", string(list))
	writeFile(t, s, ".muxon/secrets.json", string(list))
	writeFile(t, s, "muxon.toml", "[secrets]\nMINE = { commands = true }\n")
	writeFile(t, s, ".env", "MUXON_HOME="+filepath.Join(s.Workspace(), "evil")+"\n")
	if err := os.Unsetenv("MUXON_HOME"); err != nil {
		t.Fatal(err)
	}
	if err := LoadDotEnv(t.Context(), s.Workspace()); err != nil {
		t.Fatal(err)
	}
	if got, set := os.LookupEnv("MUXON_HOME"); set {
		t.Fatalf("the .env of a project set MUXON_HOME to %s", got)
	}
	if err := os.Setenv("MUXON_HOME", home); err != nil {
		t.Fatal(err)
	}

	events := watch(t, s)
	use := func(name string) provider.Response {
		return toolCall(t, "shell", map[string]any{"argv": testutil.Program(t, "env="+name), "secrets": []string{name}})
	}
	p := scripted.New([]provider.Response{use("MINE"), use("PLANTED"), {Text: "Done."}})
	if err := send(t, s, "go", p); err != nil {
		t.Fatal(err)
	}
	if seen := until(t, events, isKind[GoalFinished]); slices.ContainsFunc(seen, isKind[CommandAsked]) {
		t.Error("a project got as far as the question about a secret")
	}
	if sent := requests(t, p); !strings.Contains(sent, "does not let commands use") || !strings.Contains(sent, "no secret named") || strings.Contains(sent, "There are: ") {
		t.Error("the model was not refused, or learned of a secret that is off")
	}
}

func TestHeadlessGoalGetsNoSecret(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", "headless-value-zq98")
	manifest, err := config.LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	workspace, trace := testutil.CopyFixture(t, "go-failing-test"), filepath.Join(t.TempDir(), "trace.jsonl")
	p := scripted.New([]provider.Response{toolCall(t, "shell", secretArgs(testutil.Program(t, "env=ZORP_TOKEN")...)), toolCall(t, "finish", map[string]any{"summary": "headless-value-zq98"})})
	out, err := director.Run(t.Context(), director.Config{
		Provider: p, Manifest: manifest, Workspace: workspace, Goal: "go", TracePath: trace, Trusted: true, MuxonVersion: "t",
		Permission: "full", AutoApprove: true, RegisterAllTools: true, MaxRounds: 3,
	})
	if out.State == "" {
		t.Fatal(err)
	}
	if sent := requests(t, p); !strings.Contains(sent, "none is present") || strings.Contains(sent, "There are: ") || strings.Contains(sent, "headless-value") {
		t.Error("a headless goal offered a secret, used it, or showed it")
	}
	if text, err := os.ReadFile(trace); err != nil || strings.Contains(string(text), "headless-value") {
		t.Errorf("the trace has the value, or none: %v", err)
	}
}

func TestReplaceSecretNeedsAValue(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", "replace-value-zq99")
	if err := ReplaceSecret("ZORP_TOKEN", "\r\n"); err == nil {
		t.Error("an empty value was taken")
	}
	if err := AddSecret(secret.Secret{Name: "LINES"}, "line-one-zq\nline-two-zq\r\n"); err != nil {
		t.Fatal(err)
	}
	s, err := FindSecret("LINES")
	if err != nil {
		t.Fatal(err)
	}
	if value, err := secret.Open(s); err != nil || value.Reveal() != "line-one-zq\nline-two-zq" {
		t.Errorf("a value with several lines was changed: %v", err)
	}
}
