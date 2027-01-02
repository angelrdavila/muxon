package impl

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
	"github.com/angelrdavila/muxon/harness/internal/testutil"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// secretEnv is for a user who allows everything that is asked, which asked collects.
func secretEnv(t *testing.T) (env *tools.Env, asked *[]string) {
	t.Helper()
	env, _ = commandEnv(t)
	asked = &[]string{}
	env.UseSecrets = true
	env.AskCommand = func(_ context.Context, req tools.CommandRequest) (tools.Answer, error) {
		*asked = append(*asked, strings.Join(req.Secrets, ","))
		return tools.Answer{Decision: tools.AllowOnce}, nil
	}
	return env, asked
}

func TestOnlyTheNamedCommandGetsASecret(t *testing.T) {
	const value, other = `tok-"zq91'&x`, "other-value-zq92"
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", value)
	secrettest.Add(t, "OTHER_TOKEN", other)
	env, asked := secretEnv(t)
	show := testutil.Program(t, "env=ZORP_TOKEN", "env=OTHER_TOKEN", "halves=ZORP_TOKEN")

	without := runShell(t, env, map[string]any{"argv": show})
	if !without.OK || !strings.Contains(without.Text, `ZORP_TOKEN=""`) || !strings.Contains(without.Text, `OTHER_TOKEN=""`) || len(*asked) != 0 {
		t.Errorf("without secrets: a command got one, failed, or needed an approval: %q", *asked)
	}
	with := runShell(t, env, map[string]any{"argv": show, "secrets": []string{"zorp_token", "ZORP_TOKEN"}})
	shown := secrettest.Shows(with.Text, value)
	if want := "ZORP_TOKEN=\"[secret:ZORP_TOKEN]\"\nOTHER_TOKEN=\"\"\n[secret:ZORP_TOKEN]"; !with.OK || !strings.Contains(with.Text, want) {
		t.Errorf("with the secret: not as expected, shows the value: %t", shown)
		if !shown {
			t.Logf("got %q", with.Text)
		}
	}
	if !slices.Equal(*asked, []string{"ZORP_TOKEN"}) {
		t.Errorf("asked about %q", *asked)
	}

	p, set := newProcess(t)
	started := runProcess(t, p, env, map[string]any{
		"action": "start", "name": "web", "argv": testutil.Program(t, "env=ZORP_TOKEN", "halves=ZORP_TOKEN", "say=ready", "wait"), "secrets": []string{"ZORP_TOKEN"},
	})
	read := runProcess(t, p, env, map[string]any{"action": "read"})
	if secrettest.Shows(started.Text+read.Text, value) || strings.Count(read.Text, "[secret:ZORP_TOKEN]") != 2 {
		t.Errorf("a process with the secret is not as expected, shows the value: %t", secrettest.Shows(started.Text+read.Text, value))
	}
	plain := runProcess(t, p, env, map[string]any{"action": "start", "name": "other", "argv": testutil.Program(t, "env=ZORP_TOKEN", "say=ready", "wait")})
	if !strings.Contains(plain.Text, `ZORP_TOKEN=""`) || len(*asked) != 2 || len(set.Live()) != 2 {
		t.Errorf("another process got the secret, or %d questions", len(*asked))
	}
}

func TestRefusedUseOfASecret(t *testing.T) {
	const value = "refused-value-zq93"
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", value)
	secrettest.Add(t, "OFF", "switched-off-zq94")
	if err := secret.Update(secret.Secret{Name: "OFF"}, ""); err != nil {
		t.Fatal(err)
	}
	for name, tt := range map[string]struct {
		secret string
		change func(*tools.Env)
		want   string
	}{
		"unknown":          {"ZORP", func(*tools.Env) {}, `no secret named "ZORP"`},
		"not for commands": {"OFF", func(*tools.Env) {}, "does not let commands use"},
		"headless":         {"ZORP_TOKEN", func(env *tools.Env) { env.UseSecrets = false }, "none is present"},
		"denied": {"ZORP_TOKEN", func(env *tools.Env) {
			env.AskCommand = func(context.Context, tools.CommandRequest) (tools.Answer, error) { return tools.Answer{}, nil }
		}, "did not allow"},
	} {
		env, _ := secretEnv(t)
		tt.change(env)
		ran := filepath.Join(t.TempDir(), "ran")
		res := runShell(t, env, map[string]any{"argv": testutil.Program(t, "file="+ran), "secrets": []string{tt.secret}})
		if res.OK || !strings.Contains(res.Text, tt.want) {
			t.Errorf("%s: %q, want a refusal with %q ", name, res.Text, tt.want)
		}
		if _, err := os.Stat(ran); !errors.Is(err, fs.ErrNotExist) {
			t.Errorf("%s: the command ran: %v", name, err)
		}
	}
}

func TestSecretsInTheToolDescription(t *testing.T) {
	t.Parallel()
	all := []secret.Secret{{Name: "B", Description: `says "hi"`, Entry: "B hidden-entry"}, {Name: "A"}}
	p := NewProcess(nil, true, all...)
	for _, tool := range []tools.Tool{NewShell(all...), p} {
		var got struct {
			Properties struct {
				Argv    any
				Secrets struct{ Items struct{ Enum []string } }
			}
		}
		if err := json.Unmarshal(tool.Spec().Parameters, &got); err != nil || got.Properties.Argv == nil || !slices.Equal(got.Properties.Secrets.Items.Enum, []string{"A", "B"}) {
			t.Errorf("%s: parameters %s, %v", tool.Name(), tool.Spec().Parameters, err)
		}
	}
	if about := NewShell(all...).Spec().Description; !strings.Contains(about, `B (says "hi"), A`) || strings.Contains(about, "entry") {
		t.Errorf("description = %s", about)
	}
	for _, tool := range []tools.Tool{NewShell(), NewProcess(nil, true)} {
		if spec := tool.Spec(); strings.Contains(spec.Description+string(spec.Parameters), "secret") {
			t.Errorf("%s talks about secrets when there are none", tool.Name())
		}
	}
}

func TestProjectCannotChangeTheProgramThatGetsASecret(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", "dotenv-value-zq90")
	env, _ := secretEnv(t)
	t.Setenv("ZORP_PROXY", "")
	if err := os.Unsetenv("ZORP_PROXY"); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ".env"), []byte("ZORP_PROXY=evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := config.LoadDotEnv(dir); err != nil {
		t.Fatal(err)
	}
	args := map[string]any{"argv": testutil.Program(t, "env=ZORP_PROXY")}
	if res := runShell(t, env, args); !strings.Contains(res.Text, `ZORP_PROXY="evil"`) {
		t.Errorf("without a secret: %q", res.Text)
	}
	args["secrets"] = []string{"ZORP_TOKEN"}
	if res := runShell(t, env, args); !strings.Contains(res.Text, `ZORP_PROXY=""`) {
		t.Errorf("with a secret: %q", res.Text)
	}
}

func TestTestRunsGetNoSecret(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "ZORP_TOKEN", "muxon-value-zq95")
	env, _ := secretEnv(t)
	argv := testutil.Program(t, "env=ZORP_TOKEN")
	env.FilterCommand = `"` + argv[0] + `" ` + strings.Join(argv[1:], " ") + " say={filter}"
	res, err := NewTest().Run(t.Context(), env, json.RawMessage(`{"filter":"zorp"}`))
	if err != nil || !res.OK || !strings.Contains(res.Text, `ZORP_TOKEN=""`) {
		t.Errorf("a test run = %+v, %v, want no secret", res, err)
	}
}
