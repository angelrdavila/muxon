package tui

import (
	"strings"

	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
	"github.com/angelrdavila/muxon/harness/internal/director"
)

type toolMsg struct {
	act director.ToolActivity
}

func renderToolGroup(group []app.ToolCall, expanded bool, width int) string {
	if len(group) == 1 || expanded {
		rows := make([]string, len(group))
		for i, call := range group {
			summary := call.Summary
			if !call.Done {
				summary = "running…"
			}
			if len(call.Images) > 0 {
				summary += " · /picture opens it"
			}
			rows[i] = renderToolRow(call.Title, summary, toolBullet(call.Done, call.OK), call.Done && !call.OK, width)
		}
		return strings.Join(rows, "\n")
	}
	done, ok := true, true
	for _, call := range group {
		done = done && call.Done
		ok = ok && (call.OK || !call.Done)
	}
	title, summary := app.DescribeGroup(group)
	return renderToolRow(title, summary, toolBullet(done, ok), false, width-18) + mutedStyle.Render("  (ctrl+o expand)")
}

func renderToolRow(title, detail string, bullet lipgloss.Style, failed bool, width int) string {
	head := "  " + bullet.Render("●") + " " + textStyle.Bold(true).Render(truncateRight(title, width-6))
	if detail == "" {
		return head
	}
	style := mutedStyle
	if failed {
		style = errorStyle
	}
	return head + "\n" + mutedStyle.Render("    ⎿  ") + style.Render(truncateRight(detail, width-8))
}

func toolBullet(done, ok bool) lipgloss.Style {
	switch {
	case !done:
		return accentStyle
	case ok:
		return successStyle
	default:
		return errorStyle
	}
}

func truncateRight(s string, n int) string {
	r := []rune(s)
	if n < 2 || len(r) <= n {
		return s
	}
	return string(r[:n-1]) + "…"
}
