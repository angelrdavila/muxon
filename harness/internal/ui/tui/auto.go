package tui

import "strings"

// setAuto turns auto mode on or off. It also applies to a goal that is running.
func (m *Model) setAuto(on bool) {
	err := m.session.SetAuto(on)
	switch {
	case err != nil:
		m.appendLine("[error] " + err.Error())
	case on:
		m.appendLine("[harness] auto mode on · commands and sites don't ask, except after web content and for your secrets")
	default:
		m.appendLine("[harness] auto mode off · muxon asks before it runs a command or opens a site")
	}
}

func (m *Model) autoCommand(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		m.setAuto(!m.session.Auto())
	case "on":
		m.setAuto(true)
	case "off":
		m.setAuto(false)
	default:
		m.appendLine("usage: /auto [on|off]")
	}
}
