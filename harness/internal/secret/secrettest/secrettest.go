// Package secrettest sets up secrets for tests, in a muxon home of their own and with a keyring
// in memory.
package secrettest

import (
	"encoding/base64"
	"encoding/json"
	"net/url"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/mask"
	"github.com/angelrdavila/muxon/harness/internal/secret"
)

// Use gives the test a muxon home and a keyring without secrets. The test can't be parallel.
func Use(t testing.TB) (home string, ring config.SecretStore) {
	t.Helper()
	home, ring = t.TempDir(), config.NewMemoryKeyring()
	t.Setenv("MUXON_HOME", home)
	config.SetSecretStore(ring)
	t.Cleanup(func() {
		config.SetSecretStore(nil)
		mask.Forget()
	})
	return home, ring
}

// Add saves a secret for commands.
func Add(t testing.TB, name, value string) secret.Secret {
	t.Helper()
	if err := secret.Add(secret.Secret{Name: name, Description: "for the test of " + name, Commands: true}, value); err != nil {
		t.Fatal(err)
	}
	s, err := secret.Find(name)
	if err != nil {
		t.Fatal(err)
	}
	return s
}

// Shows reports whether text has value, also in an encoding. Tests must not print text then.
func Shows(text, value string) bool {
	quoted, err := json.Marshal(value)
	if err != nil {
		return true
	}
	for _, form := range []string{value, strings.Trim(string(quoted), `"`), url.QueryEscape(value), base64.StdEncoding.EncodeToString([]byte(value))} {
		if strings.Contains(text, form) {
			return true
		}
	}
	return false
}
