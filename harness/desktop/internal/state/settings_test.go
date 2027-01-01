package state

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/config"
)

func values(p app.ProviderInfo) map[string]string {
	got := map[string]string{}
	for _, field := range ProviderFields(p) {
		got[field.ID] = field.Value
	}
	return got
}

// TestFieldsKeepEverySetting fills in every setting of a provider, so that one that
// is new in the catalog must get a field here or a reason not to have one.
func TestFieldsKeepEverySetting(t *testing.T) {
	// A sign-in is set up in catalog.json, whether a plan pays is not a setting, and model
	// files have their own part of the page.
	noField := map[string]bool{"MaxConc": true, "MuxonServer": true, "SignIn": true, "PlanPays": true, "ModelPaths": true}
	var own config.ProviderDef
	def := reflect.ValueOf(&own).Elem()
	for i := range def.NumField() {
		switch at := def.Field(i); at.Kind() {
		case reflect.String:
			at.SetString("zorp-" + def.Type().Field(i).Name)
		case reflect.Int:
			at.SetInt(7)
		case reflect.Bool:
			at.SetBool(true)
		case reflect.Slice:
			at.Set(reflect.ValueOf([]string{"zorp-*", "other"}))
		case reflect.Pointer:
			at.Set(reflect.New(at.Type().Elem()))
		default:
			t.Fatalf("no value for %s", def.Type().Field(i).Name)
		}
	}
	filled := values(app.ProviderInfo{Own: own})
	got, err := ApplyFields(own, filled)
	if err != nil || !reflect.DeepEqual(got, own) {
		t.Errorf("saving without a change = %+v, %v, want %+v", got, err, own)
	}
	got, err = ApplyFields(config.ProviderDef{}, filled)
	if err != nil {
		t.Fatal(err)
	}
	for i := range def.NumField() {
		name := def.Type().Field(i).Name
		if same := reflect.DeepEqual(reflect.ValueOf(got).Field(i).Interface(), def.Field(i).Interface()); same == noField[name] {
			t.Errorf("%s has a field: %t", name, same)
		}
	}
}

func TestProviderFields(t *testing.T) {
	p := app.ProviderInfo{Own: config.ProviderDef{API: "zorp_chat"}, Defaults: config.ProviderDef{API: "openai_chat", BaseURL: "https://shipped"}}
	for _, field := range ProviderFields(p) {
		switch field.ID {
		case "base_url":
			if field.Value != "" || field.Default != "https://shipped" {
				t.Errorf("address = %q, default %q", field.Value, field.Default)
			}
		case "api":
			last := field.Choices[len(field.Choices)-1]
			if len(field.Choices) != len(config.ProviderAPIs)+1 || last.Value != "zorp_chat" || field.Value != "zorp_chat" {
				t.Errorf("protocols = %+v, chosen %q, want the unknown one too", field.Choices, field.Value)
			}
		}
	}
	if got := values(app.ProviderInfo{})["api"]; got != config.ProviderAPIs[0] {
		t.Errorf("a new provider speaks %q", got)
	}
	if _, err := ApplyFields(config.ProviderDef{}, map[string]string{"order": "first"}); err == nil {
		t.Error("a position that is not a number was accepted")
	}
}

func TestKeyTexts(t *testing.T) {
	provider := func(from config.KeySource, saved bool, err error) app.ProviderInfo {
		p := app.ProviderInfo{KeyFrom: from, KeySaved: saved, KeyErr: err}
		p.Def.APIKeyEnv = "ZORP_KEY"
		return p
	}
	local := app.ProviderInfo{}
	local.Local = true
	browser := provider(config.KeyNotFound, false, nil)
	browser.Def.SignIn = &config.SignInDef{}
	signedIn := browser
	signedIn.SignedIn, signedIn.KeyFrom = true, config.KeyInEnv
	for _, tt := range []struct {
		name           string
		p              app.ProviderInfo
		short, details string
		tone           Tone
	}{
		{"none", provider(config.KeyNotFound, false, nil), "Needs a key", "no key", Plain},
		{"browser", browser, "Needs a sign-in or a key", "no key", Plain},
		{"signed in", signedIn, "Signed in", "uses your sign-in", Good},
		{"local", local, "No key needed", "", Plain},
		{"variable", provider(config.KeyInEnv, false, nil), "Key found", "variable ZORP_KEY.", Good},
		{"variable and saved", provider(config.KeyInEnv, true, nil), "Key found", "before the saved key", Good},
		{"saved", provider(config.KeyInKeyring, true, nil), "Key found", "keychain", Good},
		{"opencode", provider(config.KeyInOpenCode, false, nil), "Key found", "OpenCode", Good},
		{"locked", provider(config.KeyNotFound, false, errors.New("the keychain is locked")), "Key can't be read", "the keychain is locked", Bad},
	} {
		if short, tone := KeyShort(tt.p); short != tt.short || tone != tt.tone {
			t.Errorf("%s: KeyShort() = %q, %v", tt.name, short, tone)
		}
		if got := KeyDetails(tt.p); !strings.Contains(got, tt.details) {
			t.Errorf("%s: KeyDetails() = %q, want %q in it", tt.name, got, tt.details)
		}
	}
}

func TestSignInDetails(t *testing.T) {
	for want, change := range map[string]func(*app.ProviderInfo){
		"in place of a key":    func(*app.ProviderInfo) {},
		"plan of your account": func(p *app.ProviderInfo) { p.Def.SignIn.Plan = true },
		"a key of its own":     func(p *app.ProviderInfo) { p.Def.SignIn.Flow = config.SignInKey },
		"You are signed in.":   func(p *app.ProviderInfo) { p.SignedIn = true },
		"as ada@example.com":   func(p *app.ProviderInfo) { p.SignedIn, p.Account = true, "ada@example.com" },
	} {
		p := app.ProviderInfo{}
		p.Def.SignIn = &config.SignInDef{}
		change(&p)
		if got := SignInDetails(p); !strings.Contains(got, want) {
			t.Errorf("SignInDetails() = %q, want %q in it", got, want)
		}
	}
}

func TestModelChoices(t *testing.T) {
	manifest := &config.Manifest{Models: []config.ModelDef{
		{ID: "z1", Provider: "zorp", Model: "org/one"}, {ID: "l1", Provider: "lan", Model: "llama"},
	}}
	found := app.Settings{Models: manifest.Models, Providers: []app.ProviderInfo{
		{ProviderChoice: app.ProviderChoice{ID: "zorp", Title: "Zorp"}}, {ProviderChoice: app.ProviderChoice{ID: "lan", Title: "LAN"}},
	}}
	conn := app.Connection{ProviderID: "zorp", Manifest: manifest}
	listed := []string{"org/one", "org/two"}

	want := []Choice{{"z1", "org/one"}, {"zorp/org/two", "org/two"}}
	if got := ModelChoices(found, "zorp", conn, listed, ""); !reflect.DeepEqual(got, want) {
		t.Errorf("models of zorp = %v, want %v", got, want)
	}
	want = []Choice{{"z1", "org/one · Zorp"}, {"l1", "llama · LAN"}, {"zorp/org/two", "org/two · Zorp"}, {"gone", "gone (unknown)"}}
	if got := ModelChoices(found, "", conn, listed, "gone"); !reflect.DeepEqual(got, want) {
		t.Errorf("all models = %v, want %v", got, want)
	}

	models, err := NewModels(found, conn, listed, []string{"z1", "zorp/org/two", "gone"})
	if err != nil || len(models) != 1 || models[0].ID != "zorp/org/two" || models[0].Provider != "zorp" || models[0].Model != "org/two" {
		t.Errorf("NewModels() = %+v, %v", models, err)
	}
	if !MatchesWords("Org/Two · Zorp", "zorp two") || MatchesWords("org/one", "one two") {
		t.Error("MatchesWords() does not look for every word")
	}
}

func TestConnectedText(t *testing.T) {
	zorp := app.ProviderInfo{ProviderChoice: app.ProviderChoice{ID: "zorp", Title: "Zorp"}}
	lan := app.ProviderInfo{ProviderChoice: app.ProviderChoice{ID: "lan", Title: "LAN"}}
	found := app.Settings{Providers: []app.ProviderInfo{zorp, lan}, Next: "zorp"}
	if got := ConnectedText(zorp, "one", found, Now); got != "Connected to Zorp with one. This chat uses it from now on. New chats start with it." {
		t.Errorf("ConnectedText() = %q", got)
	}
	if got := ConnectedText(zorp, "one", found, NextGoal); !strings.Contains(got, "from the next goal on. The running goal keeps its model.") {
		t.Errorf("ConnectedText() = %q", got)
	}
	if got := ConnectedText(lan, "", found, NewChats); !strings.HasPrefix(got, "Connected to LAN. New chats still start with Zorp") {
		t.Errorf("ConnectedText() = %q", got)
	}
}
