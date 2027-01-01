package ui

import (
	"context"

	"github.com/wailsapp/wails/v3/pkg/fluidui"

	"github.com/angelrdavila/muxon/harness/desktop/internal/state"
	"github.com/angelrdavila/muxon/harness/internal/app"
)

// signIn is a sign-in that waits for the user in the browser. Its fields belong to the UI
// thread.
type signIn struct {
	waiting *fluidui.Property[bool]
	// address is the page of the provider, and stop gives the sign-in up.
	address string
	stop    context.CancelFunc
}

func newSignIn() *signIn {
	return &signIn{waiting: fluidui.NewProperty(false), stop: func() {}}
}

// signInSection lets the user sign in to p, if it offers that.
func (v *settingsView) signInSection(p app.ProviderInfo) []fluidui.Element {
	if !p.CanSignIn() {
		return nil
	}
	actions := []fluidui.Element{v.button("settings-signin", p.SignInLabel(), fluidui.Default, func() { v.startSignIn(p) })}
	if p.SignedIn {
		actions = append(actions, v.button("settings-signout", "Sign out", fluidui.Outline, func() { v.signOut(p) }))
	}
	while := func(id, label string, do func()) fluidui.Element {
		return fluidui.Button(label).ID(id).Variant(fluidui.Outline).Small().NoShrink().BindVisible(v.signIn.waiting).OnClick(do)
	}
	actions = append(actions,
		while("settings-signin-stop", "Stop waiting", func() { v.signIn.stop() }),
		while("settings-signin-copy", "Copy the address", v.copyAddress))
	return []fluidui.Element{fluidui.NewSeparator(), heading("Sign-in"), plain(state.SignInDetails(p)), buttons(actions...)}
}

func (v *settingsView) copyAddress() {
	if err := v.w.ui.Clipboard.WriteText(v.signIn.address); err != nil {
		v.fail(err)
		return
	}
	v.say("Copied. Open the address in a browser on this computer.", state.Plain)
}

// startSignIn opens the page of the provider in the browser, waits for the user and then
// connects the provider.
func (v *settingsView) startSignIn(p app.ProviderInfo) {
	if !v.ready.Get() {
		return
	}
	if err := v.idle(); err != nil {
		v.fail(err)
		return
	}
	ctx, stop := context.WithCancel(v.ctx)
	v.signIn.stop = stop
	var said string
	v.run("Opening your browser…", func(context.Context) error {
		defer stop()
		defer v.w.ui.Post(func() { v.signIn.waiting.Set(false) })
		attempt, err := app.StartSignIn(ctx, p.ID)
		if err == nil {
			defer attempt.Close()
			v.w.ui.Post(func() { v.showSignIn(p, attempt.URL) })
			said, err = attempt.Finish(ctx)
		}
		if ctx.Err() != nil {
			return nil
		}
		return err
	}, func() string {
		if said == "" {
			return "muxon stopped waiting. You did not sign in."
		}
		v.w.ui.Post(func() { v.connectAfter(p.ID, said) })
		return said
	})
}

func (v *settingsView) showSignIn(p app.ProviderInfo, address string) {
	v.signIn.address = address
	v.signIn.waiting.Set(true)
	if err := v.w.openURL(address); err != nil {
		v.say("muxon could not open your browser: "+err.Error()+". Copy the address and open it yourself.", state.Bad)
		return
	}
	v.say("Sign in to "+p.Title+" on the page in your browser. muxon waits for you.", state.Plain)
}

// connectAfter connects a provider after a sign-in, and also repeats what that said.
func (v *settingsView) connectAfter(id, signedIn string) {
	p, ok := state.FindProvider(v.found, id)
	if !ok {
		return
	}
	work, said, err := v.connecting(p, "", "")
	if err != nil {
		v.fail(err)
		return
	}
	v.run(signedIn+" Connecting…", work, func() string { return signedIn + " " + said() })
}

func (v *settingsView) signOut(p app.ProviderInfo) {
	var said string
	v.run("", func(ctx context.Context) error {
		var err error
		said, err = app.SignOut(ctx, p.ID)
		return err
	}, func() string { return said })
}
