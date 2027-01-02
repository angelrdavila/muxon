package impl

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/browser"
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
	return withNames(parameters, `"secrets":{"type":"array","items":{"type":"string","enum":NAMES}}`, all)
}

// withSecret adds the name of one secret to the parameters of a tool if there are any.
func withSecret(parameters string, all []secret.Secret) json.RawMessage {
	return withNames(parameters, `"secret":{"type":"string","enum":NAMES}`, all)
}

func withNames(parameters, property string, all []secret.Secret) json.RawMessage {
	names, err := json.Marshal(secretNames(all))
	if err != nil || len(all) == 0 {
		return json.RawMessage(parameters)
	}
	property = strings.Replace(property, "NAMES", string(names), 1)
	return json.RawMessage(strings.Replace(parameters, `"properties":{`, `"properties":{`+property+",", 1))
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
		if !slices.ContainsFunc(found, func(f secret.Secret) bool { return f.Name == s.Name }) {
			found = append(found, s)
		}
	}
	return found, nil
}

// aboutSiteSecrets tells the model which secrets it can type into a page. It is empty without any.
func aboutSiteSecrets(all []secret.Secret) string {
	if len(all) == 0 {
		return ""
	}
	parts := make([]string, len(all))
	for i, s := range all {
		parts[i] = describeSecrets(all[i:i+1]) + " for " + strings.Join(s.Sites, " and ")
	}
	return ". type with secret instead of text enters a secret of the user by its name. You never see the value, " +
		"and the user has to approve it. There are: " + strings.Join(parts, ", ")
}

// unlock returns what reads a secret for a field of a page, after it checked that the secret is
// for the site of that field and the user allowed it.
func unlock(env *tools.Env, name string) browser.Unlock {
	return func(ctx context.Context, field browser.Field) (secret.Value, error) {
		s, err := secret.Find(name)
		if err != nil {
			return secret.Value{}, err
		}
		if !s.UsableOn(field.Site) {
			return secret.Value{}, fmt.Errorf("the user does not let the secret %s be used on %s. They can add this site to it if it is the right one", s.Name, field.Site.Site())
		}
		req := tools.SiteRequest{Address: field.Site, Secret: s.Name, Field: field.Name}
		if field.Page != field.Site.Site() {
			req.Page = field.Page
		}
		if err := env.ApproveSecret(ctx, req); err != nil {
			return secret.Value{}, err
		}
		return secret.Open(s)
	}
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
