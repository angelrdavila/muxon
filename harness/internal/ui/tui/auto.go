package tui

import (
	"strings"

	"github.com/PLACEHOLDER/muxon/harness/internal/config"
	"github.com/PLACEHOLDER/muxon/harness/internal/tools"
)

const (
	permissionEdit = "edit"
	permissionFull = "full"
)

func newApprovals(opt Options) *tools.CommandApprovals {
	approvals := tools.NewCommandApprovals(config.CapPermission(permissionFull, opt.MaxPermission) == permissionFull)
	approvals.SetAuto(opt.Permission == permissionFull)
	return approvals
}

// permission is the tier for the next goal. Auto mode is the full tier.
func (m Model) permission() string {
	switch {
	case m.approvals.Auto():
		return permissionFull
	case m.opt.Permission == permissionFull:
		return permissionEdit
	default:
		return m.opt.Permission
	}
}

// setAuto turns auto mode on or off. It also applies to a goal that is running.
func (m *Model) setAuto(on bool) {
	switch {
	case !m.approvals.SetAuto(on):
		m.appendLine("[error] auto mode is not allowed: max_permission is " + m.opt.MaxPermission)
	case on:
		m.appendLine("[harness] auto mode on · commands run without asking, except after web content")
	default:
		m.appendLine("[harness] auto mode off · muxon asks before it runs a command")
	}
}

func (m *Model) autoCommand(arg string) {
	switch strings.ToLower(strings.TrimSpace(arg)) {
	case "":
		m.setAuto(!m.approvals.Auto())
	case "on":
		m.setAuto(true)
	case "off":
		m.setAuto(false)
	default:
		m.appendLine("usage: /auto [on|off]")
	}
}
