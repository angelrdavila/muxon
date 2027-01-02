package app

import (
	"errors"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/secret"
)

const (
	// AboutSecrets tells the user what secrets are, and what they are not.
	AboutSecrets = "The model can use a secret by its name and doesn't see the value, which is only in the keychain of your system. " +
		"muxon asks you each time before a command gets one or it is typed into a website, also in auto mode, unless you allowed the same for the session. " +
		"A command or website that gets a secret can do anything with it, so allow only those that you trust. " +
		"muxon hides the value where a program or a page shows it, but not if it was changed first."

	// SecretsUnread is the start of what the user learns when a goal runs without some secrets.
	SecretsUnread = "Some secrets can't be used, and muxon can't hide them in what programs print: "
)

// Secrets returns what the user saved for the model to use, by name and without the values.
func Secrets() ([]secret.Secret, error) { return secret.List() }

// FindSecret returns one of [Secrets].
func FindSecret(name string) (secret.Secret, error) { return secret.Find(name) }

// AddSecret saves a new secret. The line end after a value that was piped or pasted is no part
// of it.
func AddSecret(s secret.Secret, value string) error { return secret.Add(s, cleanValue(value)) }

// ChangeSecret saves the description and the rules of a secret, and its value unless that is
// empty. Nobody can read the value that it has.
func ChangeSecret(s secret.Secret, value string) error { return secret.Update(s, cleanValue(value)) }

// ReplaceSecret saves another value for a secret.
func ReplaceSecret(name, value string) error {
	s, err := secret.Find(name)
	if err != nil {
		return err
	}
	if value = cleanValue(value); value == "" {
		return errors.New("the new value is empty")
	}
	return secret.Update(s, value)
}

// RemoveSecret deletes a secret and its value.
func RemoveSecret(name string) error { return secret.Remove(name) }

func cleanValue(value string) string { return strings.TrimRight(value, "\r\n") }

// SecretUse says where a secret may be used.
func SecretUse(s secret.Secret) string {
	sites := strings.Join(s.Sites, ", ")
	switch {
	case s.Commands && sites != "":
		return "Commands that you allow, and " + sites
	case s.Commands:
		return "Commands that you allow"
	case sites != "":
		return sites
	}
	return "Nowhere, turned off"
}
