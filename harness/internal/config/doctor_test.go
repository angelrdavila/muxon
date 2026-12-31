package config

import (
	"fmt"
	"strings"
	"testing"
)

func TestDoctorReportsMissingKeyNotValue(t *testing.T) {
	t.Setenv("DOCTOR_TEST_KEY", "")
	m, err := LoadEmbeddedManifest()
	if err != nil {
		t.Fatal(err)
	}
	m.Providers["deepinfra"] = ProviderDef{
		BaseURL:   "https://example.com",
		APIKeyEnv: "DOCTOR_TEST_KEY",
	}
	rep := RunDoctor(m)
	text := strings.Join(rep.Lines, "\n")
	if !strings.Contains(text, "DOCTOR_TEST_KEY") {
		t.Fatalf("%s", text)
	}
	if strings.Contains(text, "secret") {
		t.Fatalf("leaked secret in %s", text)
	}
}

func TestDoctorReportsASignIn(t *testing.T) {
	useSmallKeyring(t)
	m := &Manifest{
		Roles:     map[string]RoleDef{"worker": {ModelID: "zorp-1"}},
		Models:    []ModelDef{{ID: "zorp-1", Provider: "zorp", Model: "one"}},
		Providers: map[string]ProviderDef{"zorp": {APIKeyEnv: "ZORP_KEY", SignIn: &SignInDef{Issuer: "https://a.example", ClientID: "muxon"}}},
	}
	for _, want := range []bool{false, true} {
		if text := strings.Join(RunDoctor(m).Lines, "\n"); !strings.Contains(text, fmt.Sprintf("signed in: %t", want)) || strings.Contains(text, "the-token") {
			t.Errorf("doctor says, want signed in: %t\n%s", want, text)
		}
		if err := SaveSignIn("zorp", SignIn{Refresh: "the-token"}); err != nil {
			t.Fatal(err)
		}
	}
}
