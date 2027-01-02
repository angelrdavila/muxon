package impl

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// aboutSecrets tells the model which secrets commands can get. It is empty without any.
func aboutSecrets(all []secret.Secret) string {
	if len(all) == 0 {
		return ""
	}
	return ". secrets gives the program secrets of the user, each as the environment variable of that name. " +
		"Name only what the program reads itself: argv is not a shell, so $NAME in it stays as it is. " +
		"You never see a value, and the user has to approve each use. There are: " + describeSecrets(all)
}

func secretsAsInShell(all []secret.Secret) string {
	if len(all) == 0 {
		return ""
	}
	return ". secrets works as in shell"
}

func describeSecrets(all []secret.Secret) string {
	parts := make([]string, len(all))
	for i, s := range all {
		parts[i] = s.Name
		if s.Description != "" {
			parts[i] += " (" + s.Description + ")"
		}
	}
	return strings.Join(parts, ", ")
}

// withSecrets adds a list of secrets to the parameters of a tool if there are any.
func withSecrets(parameters string, all []secret.Secret) json.RawMessage {
	if len(all) == 0 {
		return json.RawMessage(parameters)
	}
	names, err := json.Marshal(secretNames(all))
	if err != nil {
		return json.RawMessage(parameters)
	}
	return json.RawMessage(strings.Replace(parameters, `"properties":{`,
		`"properties":{"secrets":{"type":"array","items":{"type":"string","enum":`+string(names)+`}},`, 1))
}

// secretNames returns the names in alphabetical order.
func secretNames(all []secret.Secret) []string {
	names := make([]string, len(all))
	for i, s := range all {
		names[i] = s.Name
	}
	slices.Sort(names)
	return names
}

// commandSecrets returns the secrets that a command asks for, as the user has them now. It does
// not read their values.
func commandSecrets(env *tools.Env, names []string) ([]secret.Secret, error) {
	if len(names) == 0 {
		return nil, nil
	}
	if !env.UseSecrets {
		return nil, errors.New("no secret can be used here, because the user has to approve it and none is present")
	}
	var found []secret.Secret
	for _, name := range names {
		s, err := secret.Find(name)
		if err != nil {
			return nil, err
		}
		if !s.Commands {
			return nil, fmt.Errorf("the user does not let commands use the secret %s", s.Name)
		}
		if !slices.Contains(found, s) {
			found = append(found, s)
		}
	}
	return found, nil
}

// secretVariables reads the values for the environment of a command that the user approved.
func secretVariables(all []secret.Secret) ([]string, error) {
	var variables []string
	for _, s := range all {
		value, err := secret.Open(s)
		if err != nil {
			return nil, err
		}
		variables = append(variables, s.Name+"="+value.Reveal())
	}
	return variables, nil
}
