package ui

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"unicode"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/secret"
)

const (
	secretCommands = "Commands can use it, each after I allowed it"
	secretLines    = "The field takes one line. For a value with several lines, such as a private key, send the file to this command in a terminal: muxon secrets add <name>"
)

var secretAbout = state.Field{ID: "description", Label: "What it is for", Default: "GitHub, only reads", Help: "The model reads this to know when to use it."}

var secretSites = state.Field{ID: "sites", Label: "Websites", Default: "https://example.com", Help: "The model can type it into fields of these websites, each time after you allowed it. Put spaces between several. Leave it empty for a secret that only commands use."}

// secrets lists the secrets and adds one, or changes the one that is open.
func (v *settingsView) secrets() []fluidui.Element {
	for _, s := range v.found.Secrets {
		if s.Name == v.at.secret {
			return v.secret(s)
		}
	}
	v.at.secret = ""
	name := state.Field{ID: "name", Label: "Name", Default: "GH_TOKEN", Help: "A command gets the value in the environment variable of this name."}
	parts := []fluidui.Element{fluidui.Text("Secrets").FontSize(18).Weight(700).Fluid(), plain(app.AboutSecrets)}
	for i, s := range v.found.Secrets {
		about := app.SecretUse(s)
		if s.Description != "" {
			about = s.Description + " · " + about
		}
		parts = append(parts, modelRow(s.Name, about, fluidui.FlexRow(
			v.button(fmt.Sprintf("settings-secret-edit-%d", i), "Edit", fluidui.Outline, func() { v.turnTo(page{name: secretsPage, secret: s.Name}) }),
			v.button(fmt.Sprintf("settings-secret-remove-%d", i), "Remove", fluidui.Outline, func() { v.removeSecret(s) }),
		).Gap(8).NoShrink()))
	}
	return append(parts, fluidui.NewSeparator(), heading("Add a secret"),
		v.textField("settings-secret-name", name),
		v.secretValue("Value", v.addSecret),
		v.textField("settings-secret-about", secretAbout),
		v.textField("settings-secret-sites", secretSites),
		v.secretSwitch(true),
		buttons(v.button("settings-save", "Save the secret", fluidui.Default, v.addSecret)),
		plain(secretLines),
	)
}

func (v *settingsView) secret(s secret.Secret) []fluidui.Element {
	about := secretAbout
	about.Value = s.Description
	sites := secretSites
	sites.Value = strings.Join(s.Sites, " ")
	save := func() { v.changeSecret(s) }
	return []fluidui.Element{
		fluidui.Text(s.Name).FontSize(18).Weight(700).Fluid(),
		plain("muxon can't show you the value. An empty field keeps it."),
		v.secretValue("New value", save),
		v.textField("settings-secret-about", about),
		v.textField("settings-secret-sites", sites),
		v.secretSwitch(s.Commands),
		buttons(
			v.button("settings-save", "Save the changes", fluidui.Default, save),
			v.button("settings-secret-back", "Back", fluidui.Outline, func() { v.forget(v.at); v.turnTo(page{name: secretsPage}) }),
			v.button("settings-remove", "Remove the secret", fluidui.Destructive, func() { v.removeSecret(s) }),
		),
	}
}

func (v *settingsView) secretValue(label string, enter func()) fluidui.Element {
	return fluidui.NewField(fluidui.FieldProps{Label: label}, v.hiddenField(label, "Paste the value", enter)).Fluid()
}

// secretSwitch says whether commands can use the secret of the page. It is saved with the page.
func (v *settingsView) secretSwitch(on bool) fluidui.Element {
	if v.switches[v.at] == nil {
		v.switches[v.at] = fluidui.NewProperty(on)
	}
	return fluidui.FlexRow(
		fluidui.Switch().ID("settings-secret-commands").AccessibleName(secretCommands).BindChecked(v.switches[v.at]).BindEnabled(v.ready),
		fluidui.Text(secretCommands).FontSize(14),
	).Gap(10).Align(fluidui.AlignCenter)
}

// typedSecret is what the user filled in on the page, for a secret with that name.
func (v *settingsView) typedSecret(name string) (s secret.Secret, value string) {
	s = secret.Secret{Name: name, Description: v.values()["description"], Sites: splitSites(v.values()["sites"])}
	if on := v.switches[v.at]; on != nil {
		s.Commands = on.Get()
	}
	return s, v.input("key", "").Get()
}

func splitSites(typed string) []string {
	return strings.FieldsFunc(typed, func(r rune) bool { return unicode.IsSpace(r) || r == ',' })
}

func (v *settingsView) addSecret() {
	at := v.at
	s, value := v.typedSecret(strings.TrimSpace(v.values()["name"]))
	if value == "" {
		v.fail(errors.New("paste the value first"))
		return
	}
	v.run("", func(context.Context) error { return app.AddSecret(s, value) }, func() string {
		v.forget(at)
		return "Saved " + s.Name + " in the keychain of your system."
	})
}

func (v *settingsView) changeSecret(old secret.Secret) {
	at := v.at
	s, value := v.typedSecret(old.Name)
	v.run("", func(context.Context) error { return app.ChangeSecret(s, value) }, func() string {
		v.forget(at)
		if v.at == at {
			v.at = page{name: secretsPage}
		}
		return "Saved the changes of " + s.Name + "."
	})
}

func (v *settingsView) removeSecret(s secret.Secret) {
	v.w.ask("Remove "+s.Name+"?", "muxon deletes its value from the keychain of your system. Where you got it from, it stays valid.",
		choice{label: "Keep it"},
		choice{label: "Remove", variant: fluidui.Destructive, do: func() {
			v.run("", func(context.Context) error { return app.RemoveSecret(s.Name) }, func() string {
				v.forget(page{name: secretsPage, secret: s.Name})
				return "Removed " + s.Name + "."
			})
		}})
}
