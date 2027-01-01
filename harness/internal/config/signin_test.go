package config

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/go-cmp/cmp"
)

// smallKeyring takes entries of the size that Windows takes, and counts them.
type smallKeyring struct {
	memoryKeyring
	failAt string
}

func (k *smallKeyring) Set(service, user, secret string) error {
	if len(secret) > 2560 {
		return errors.New("data passed to Set was too big")
	}
	if k.failAt != "" && strings.HasSuffix(user, k.failAt) {
		return errors.New("the keychain is locked")
	}
	return k.memoryKeyring.Set(service, user, secret)
}

func useSmallKeyring(t *testing.T) *smallKeyring {
	t.Helper()
	k := &smallKeyring{}
	SetSecretStore(k)
	t.Cleanup(func() { SetSecretStore(nil) })
	return k
}

func TestSaveSignIn(t *testing.T) {
	store := useSmallKeyring(t)
	if err := StoreProviderKey("zorp", "the-key"); err != nil {
		t.Fatal(err)
	}
	if active, err := SignedIn("zorp"); active || err != nil {
		t.Errorf("SignedIn() without a sign-in = %t, %v", active, err)
	}
	long := SignIn{
		ClientID: "app-1", Account: "ada@example.com", Access: strings.Repeat("a", 5000), Refresh: strings.Repeat("r", 3000),
		Expires: time.Date(2027, 1, 2, 3, 4, 5, 0, time.UTC),
	}
	for _, want := range []SignIn{long, {ClientID: "app-1", Refresh: "short"}, long, {ClientID: "app-1"}} {
		if err := SaveSignIn("zorp", want); err != nil {
			t.Fatal(err)
		}
		got, err := LoadSignIn("zorp")
		if diff := cmp.Diff(want, got); diff != "" || err != nil {
			t.Errorf("LoadSignIn(): %v (-want +got):\n%s", err, diff)
		}
		if active, err := SignedIn("zorp"); active != want.Active() || err != nil {
			t.Errorf("SignedIn() = %t, %v, want %t", active, err, want.Active())
		}
	}

	if err := SaveSignIn("zorp", long); err != nil {
		t.Fatal(err)
	}
	store.failAt = "/1"
	if err := SaveSignIn("zorp", long); err == nil || strings.Contains(err.Error(), "aaa") {
		t.Errorf("SaveSignIn() in a locked keychain = %v", err)
	}
	store.failAt = ""
	if got, err := LoadSignIn("zorp"); err != nil || got.Access != long.Access {
		t.Errorf("a failed save lost the sign-in: %v", err)
	}
	if err := DeleteSignIn("zorp"); err != nil {
		t.Fatal(err)
	}
	if len(store.m) != 1 {
		t.Errorf("%d entries are left, want only the key", len(store.m))
	}
	if key, err := SavedProviderKey("zorp"); key != "the-key" || err != nil {
		t.Errorf("the key is %q, %v", key, err)
	}
	if err := DeleteSignIn("zorp"); err != nil {
		t.Errorf("DeleteSignIn() without a sign-in = %v", err)
	}
}

func TestCheckSignIn(t *testing.T) {
	good := SignInDef{Issuer: "https://login.example.com", ClientID: "muxon"}
	for name, test := range map[string]struct {
		change func(*SignInDef)
		want   string
	}{
		"issuer": {func(*SignInDef) {}, ""},
		"addresses": {func(d *SignInDef) {
			d.Issuer, d.AuthorizeURL, d.TokenURL = "", "https://a.example/a", "https://a.example/t"
		}, ""},
		"on this computer": {func(d *SignInDef) { d.Issuer = "http://127.0.0.1:8080" }, ""},
		"key":              {func(d *SignInDef) { d.Flow, d.ClientID = SignInKey, "" }, ""},
		"no address":       {func(d *SignInDef) { d.Issuer = "" }, "needs an issuer"},
		"no client":        {func(d *SignInDef) { d.ClientID = "" }, "needs a client_id"},
		"unknown flow":     {func(d *SignInDef) { d.Flow = "zorp" }, `unknown sign-in flow "zorp"`},
		"unknown api":      {func(d *SignInDef) { d.API = "zorp" }, `unknown api "zorp"`},
		"in the clear":     {func(d *SignInDef) { d.TokenURL = "http://a.example/t" }, "https"},
	} {
		def := good
		test.change(&def)
		if err := def.Check(); (err == nil) != (test.want == "") || err != nil && !strings.Contains(err.Error(), test.want) {
			t.Errorf("%s: Check() = %v, want %q", name, err, test.want)
		}
	}
}

func TestShippedSignIns(t *testing.T) {
	manifest, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	for id, def := range manifest.Providers {
		if err := checkSignIn(def.SignIn); err != nil {
			t.Errorf("%s: %v", id, err)
		}
	}
	own := &SignInDef{Issuer: "https://login.example.com", ClientID: "mine"}
	merged := MergeCatalog(manifest, Catalog{Providers: map[string]ProviderDef{"openai": {SignIn: own}, "zorp": {SignIn: own}}})
	for _, id := range []string{"openai", "zorp"} {
		if merged.Providers[id].SignIn != own {
			t.Errorf("%s does not have the sign-in of the catalog", id)
		}
	}
}

func TestPlansHaveNoPrice(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	useSmallKeyring(t)
	pays := func() (provider, model bool) {
		t.Helper()
		manifest, err := LoadMergedManifest()
		if err != nil {
			t.Fatal(err)
		}
		md, err := manifest.ResolveModel("gpt-6.2-sol")
		if err != nil {
			t.Fatal(err)
		}
		return manifest.Providers["openai"].PlanPays, md.PlanPays
	}
	if provider, model := pays(); provider || model {
		t.Error("a plan pays without a sign-in")
	}
	if err := SaveSignIn("openai", SignIn{Refresh: "r"}); err != nil {
		t.Fatal(err)
	}
	if provider, model := pays(); !provider || !model {
		t.Errorf("after a sign-in the plan pays for the provider %t and its model %t", provider, model)
	}
	manifest, err := LoadMergedManifest()
	if err != nil {
		t.Fatal(err)
	}
	manifest.KeysOnly()
	if md, err := manifest.ResolveModel("gpt-6.2-sol"); err != nil || md.PlanPays || manifest.Providers["openai"].SignIn != nil {
		t.Errorf("KeysOnly() leaves the sign-in: %+v, %v", md, err)
	}
}

func TestInstallID(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	first, err := InstallID()
	if err != nil {
		t.Fatal(err)
	}
	if len(first) != 36 || first[14] != '4' || !strings.Contains("89ab", first[19:20]) {
		t.Errorf("InstallID() = %q, want a random UUID", first)
	}
	if err := SaveLastProvider("zorp"); err != nil {
		t.Fatal(err)
	}
	if again, err := InstallID(); again != first || err != nil || LastProvider() != "zorp" {
		t.Errorf("InstallID() = %q, %v after %q; last provider %q", again, err, first, LastProvider())
	}
}
