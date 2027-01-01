package tui

import (
	"context"
	"strings"

	tea "github.com/charmbracelet/bubbletea"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

const (
	keyHint    = "paste your API key"
	signInHint = "paste the address on which the browser ended, if it can't come back to muxon"
)

// signingIn is a sign-in that waits for the user in the browser.
type signingIn struct {
	choice app.ProviderChoice
	cancel context.CancelFunc
	// attempt is nil until the sign-in is prepared.
	attempt *app.SignIn
	note    string
}

// signInStarted brings a prepared sign-in. noBrowser says why no browser opened.
type signInStarted struct {
	from      *signingIn
	attempt   *app.SignIn
	noBrowser error
	// wait returns the [signInEnded].
	wait tea.Cmd
}

// signInEnded is the end of a sign-in, with what to tell the user.
type signInEnded struct {
	from *signingIn
	said string
	err  error
}

type signInCopied struct {
	from *signingIn
	err  error
}

// beginSignIn opens the page of a provider in the browser.
func (m *Model) beginSignIn(c app.ProviderChoice) tea.Cmd {
	m.pickerOpen, m.awaitingKey = false, ""
	ctx, cancel := context.WithCancel(context.Background())
	from := &signingIn{choice: c, cancel: cancel, note: "opening your browser…"}
	m.signIn = from
	m.keyInput.SetValue("")
	m.keyInput.Placeholder = signInHint
	return tea.Batch(m.keyInput.Focus(), func() tea.Msg {
		attempt, err := app.StartSignIn(ctx, c.ID)
		if err != nil {
			return signInEnded{from: from, err: err}
		}
		wait := func() tea.Msg {
			defer attempt.Close()
			said, err := attempt.Finish(ctx)
			return signInEnded{from: from, said: said, err: err}
		}
		return signInStarted{from: from, attempt: attempt, noBrowser: openBrowser(attempt.URL), wait: wait}
	})
}

// waitForSignIn says what the user has to do.
func (m *Model) waitForSignIn(msg signInStarted) tea.Cmd {
	msg.from.attempt = msg.attempt
	msg.from.note = "waiting for you in the browser"
	if msg.noBrowser != nil {
		msg.from.note = "no browser opened (" + shortError(msg.noBrowser) + ") · copy the address and open it yourself"
	}
	return msg.wait
}

// endSignIn tells how a sign-in ended, and connects the provider after a good one.
func (m *Model) endSignIn(msg signInEnded) tea.Cmd {
	msg.from.cancel()
	if m.signIn != msg.from {
		return nil
	}
	m.signIn = nil
	m.keyInput.SetValue("")
	m.keyInput.Placeholder = keyHint
	focus := m.input.Focus()
	if msg.err != nil {
		m.appendLine("[error] " + msg.err.Error())
		return focus
	}
	m.appendLine("[harness] " + msg.said)
	choice, ok := app.FindProvider(msg.from.choice.ID)
	if !ok {
		return focus
	}
	return tea.Batch(focus, m.beginConnect(choice, ""))
}

func (m Model) updateSignIn(msg tea.KeyMsg) (tea.Model, tea.Cmd) {
	switch msg.String() {
	case "esc", "ctrl+c":
		m.signIn.cancel()
		m.signIn = nil
		m.keyInput.SetValue("")
		m.keyInput.Placeholder = keyHint
		m.appendLine("sign-in cancelled")
		cmd := m.input.Focus()
		return m, cmd
	case "ctrl+y":
		if from := m.signIn; from.attempt != nil {
			return m, func() tea.Msg { return signInCopied{from: from, err: writeClipboard(from.attempt.URL)} }
		}
		return m, nil
	case "enter":
		text := strings.TrimSpace(m.keyInput.Value())
		if text == "" || m.signIn.attempt == nil {
			return m, nil
		}
		m.keyInput.SetValue("")
		m.signIn.note = "signing in…"
		if err := m.signIn.attempt.Paste(text); err != nil {
			m.signIn.note = err.Error()
		}
		return m, nil
	}
	var cmd tea.Cmd
	m.keyInput, cmd = m.keyInput.Update(msg)
	return m, cmd
}

func (m *Model) signInCopied(msg signInCopied) {
	if m.signIn != msg.from {
		return
	}
	msg.from.note = "copied the address"
	if msg.err != nil {
		msg.from.note = "could not copy the address: " + shortError(msg.err) + " · run in a terminal: muxon auth login " + msg.from.choice.ID
	}
}

func (m Model) signInView() string {
	return accentStyle.Render(m.signIn.choice.SignInLabel()) + mutedStyle.Render("   ctrl+y copy the address · esc cancel") + "\n" + m.keyInput.View()
}
