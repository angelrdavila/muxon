package impl

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/browser"
	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
	"github.com/angelrdavila/muxon/harness/internal/security"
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

// siteSecrets saves a secret for site, one for commands only, and returns an environment whose
// user allows everything that is asked, which asked collects.
func siteSecrets(t *testing.T, site string) (env *tools.Env, asked *[]tools.SiteRequest) {
	t.Helper()
	secrettest.Use(t)
	secrettest.Add(t, "COMMANDS", "commands-value-zq61")
	if err := secret.Add(secret.Secret{Name: "LOGIN", Description: "the shop", Sites: []string{site}}, "login-value-zq62"); err != nil {
		t.Fatal(err)
	}
	asked = &[]tools.SiteRequest{}
	env = &tools.Env{Trusted: true, Session: &tools.SessionState{}, Approvals: tools.NewApprovals(true), UseSecrets: true}
	env.AskSite = func(_ context.Context, req tools.SiteRequest) (tools.Answer, error) {
		*asked = append(*asked, req)
		return tools.Answer{Decision: tools.AllowOnce}, nil
	}
	return env, asked
}

func TestSecretIsOnlyForItsSites(t *testing.T) {
	env, asked := siteSecrets(t, "https://shop.test")
	env.Approvals.SetAuto(true)
	field := func(raw, page string) browser.Field {
		address, err := security.ParseAddress(raw)
		if err != nil {
			t.Fatal(err)
		}
		return browser.Field{Name: `textbox "Word"`, Site: address, Page: page}
	}
	for name, tt := range map[string]struct{ secret, site, page, want, shownIn string }{
		"its site":             {"login", "https://shop.test/x", "https://shop.test", "", ""},
		"in another page":      {"LOGIN", "https://shop.test", "https://evil.test", "", "https://evil.test"},
		"another site":         {"LOGIN", "https://evil.test", "https://shop.test", "not let the secret LOGIN be used on https://evil.test", ""},
		"another scheme":       {"LOGIN", "http://shop.test", "", "used on http://shop.test", ""},
		"another port":         {"LOGIN", "https://shop.test:8443", "", "used on https://shop.test:8443", ""},
		"a name below it":      {"LOGIN", "https://a.shop.test", "", "used on https://a.shop.test", ""},
		"a secret for command": {"COMMANDS", "https://shop.test", "", "used on https://shop.test", ""},
		"an unknown one":       {"ZORP", "https://shop.test", "", "no secret named", ""},
	} {
		*asked = nil
		value, err := unlock(env, tt.secret)(t.Context(), field(tt.site, tt.page))
		if tt.want != "" {
			if err == nil || !strings.Contains(err.Error(), tt.want) || len(*asked) != 0 {
				t.Errorf("%s: error %v and %d questions, want %q and none", name, err, len(*asked), tt.want)
			}
			continue
		}
		if err != nil || value.Reveal() != "login-value-zq62" || len(*asked) != 1 || (*asked)[0].Secret != "LOGIN" || (*asked)[0].Page != tt.shownIn {
			t.Errorf("%s: %v, asked %+v", name, err, *asked)
		}
	}
	env.UseSecrets = false
	if _, err := unlock(env, "LOGIN")(t.Context(), field("https://shop.test", "")); err == nil || !strings.Contains(err.Error(), "no user is present") {
		t.Errorf("without a user: %v", err)
	}
}

func TestSecretsInTheBrowserDescription(t *testing.T) {
	t.Parallel()
	spec := NewBrowser(nil, nil, secret.Secret{Name: "LOGIN", Description: "the shop", Sites: []string{"https://shop.test", "https://b.test"}, Entry: "hidden-entry"}).Spec()
	if !strings.Contains(spec.Description, "LOGIN (the shop) for https://shop.test and https://b.test") || strings.Contains(spec.Description, "entry") {
		t.Errorf("description = %s", spec.Description)
	}
	var got struct {
		Properties struct{ Secret struct{ Enum []string } }
	}
	if err := json.Unmarshal(spec.Parameters, &got); err != nil || !slices.Equal(got.Properties.Secret.Enum, []string{"LOGIN"}) {
		t.Errorf("parameters %s, %v", spec.Parameters, err)
	}
	if spec := NewBrowser(nil, nil).Spec(); strings.Contains(spec.Description+string(spec.Parameters), "secret") {
		t.Error("it talks about secrets when there are none")
	}
}

// TestSecretAfterARedirect types where a page looks like the site of the secret, but is another
// one.
func TestSecretAfterARedirect(t *testing.T) {
	testutil.NeedBrowser(t, browser.Find)
	const form = `<input type="password" aria-label="Word">`
	evil := pages(t, map[string]string{"/": form})
	good := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/login" {
			http.Redirect(w, r, evil.URL, http.StatusFound)
			return
		}
		w.Header().Set("Content-Type", "text/html")
		_, _ = io.WriteString(w, form+`<iframe src="`+evil.URL+`" title="Ad"></iframe>`)
	}))
	t.Cleanup(good.Close)
	env, asked := siteSecrets(t, good.URL)
	u := &webUser{T: t, browser: browser.New(browser.Options{}), env: env}
	t.Cleanup(func() {
		if err := u.browser.Close(); err != nil {
			t.Error(err)
		}
	})
	u.tool = NewBrowser(u.browser, func() (browser.Options, error) { return browser.Options{}, nil })
	word := map[string]string{"on": `textbox "Word"`, "secret": "LOGIN"}

	u.call("open", map[string]string{"url": good.URL + "/login"})
	*asked = nil
	wantResult(t, u.call("type", word), false, "be used on "+evil.URL)
	u.call("open", map[string]string{"url": good.URL})
	*asked = nil
	res := u.call("type", word)
	wantResult(t, res, true, "\nTyped the secret LOGIN into textbox \"Word\"\n")
	if len(*asked) != 1 || (*asked)[0].Field != `textbox "Word"` || (*asked)[0].Page != "" {
		t.Errorf("asked %+v", *asked)
	}
	*asked = nil
	u.last.Text = u.last.Text[strings.Index(u.last.Text, `frame "Ad"`):]
	wantResult(t, u.call("type", word), false, "be used on "+evil.URL)
	wantResult(t, u.call("type", map[string]string{"ref": "e1", "secret": "LOGIN", "text": "x"}), false, "instead of text")
	wantResult(t, u.call("click", map[string]string{"ref": "e1", "secret": "LOGIN"}), false, "only for type")
	if len(*asked) != 0 {
		t.Errorf("asked %+v about what is refused", *asked)
	}
}
