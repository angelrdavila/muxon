package tui

import (
	"github.com/charmbracelet/lipgloss"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// Modal is an approval or trust prompt.
type Modal struct {
	Kind      string
	Decision  string
	Done      bool
	Workspace string
	// Notice is what the user must know before trusting Workspace, or before closing the chat.
	Notice string
}

// NewApprovalModal starts a tool-approval prompt.
func NewApprovalModal() *Modal {
	return &Modal{Kind: "approval"}
}

// NewTrustModal starts a first-run trust prompt for workspace.
func NewTrustModal(workspace string) *Modal {
	return &Modal{Kind: "trust", Workspace: workspace, Notice: app.TrustNotice}
}

// closeChat is the [Modal.Decision] to close a chat although its files are lost.
const closeChat = "close"

// NewCloseModal asks whether to close a chat. lost says what is deleted.
func NewCloseModal(lost string) *Modal { return &Modal{Kind: "close", Notice: lost} }

// Press applies one key. Approval: y, a, n, q. Trust: t, o, d (esc is don't). Close: k, x (esc
// keeps the chat open).
func (m *Modal) Press(key string) {
	if m == nil || m.Done {
		return
	}
	switch m.Kind {
	case "approval":
		switch key {
		case "y":
			m.Decision = "allow_once"
		case "a":
			m.Decision = "allow_session"
		case "n":
			m.Decision = "deny"
		case "q":
			m.Decision = "cancel"
		default:
			return
		}
	case "close":
		switch key {
		case "x":
			m.Decision = closeChat
		case "k", "esc":
			m.Decision = "keep"
		default:
			return
		}
	case "trust":
		switch key {
		case "t":
			m.Decision = "trust"
		case "o":
			m.Decision = "trust_once"
		case "d", "esc":
			m.Decision = "dont_trust"
		default:
			return
		}
	default:
		return
	}
	m.Done = true
}

// View renders the modal body.
func (m *Modal) View() string {
	if m == nil {
		return ""
	}
	box := lipgloss.NewStyle().Border(lipgloss.RoundedBorder()).BorderForeground(colorAccent).Padding(1, 3)
	key := func(k, label string) string {
		return accentStyle.Bold(true).Render(k) + " " + mutedStyle.Render(label)
	}
	if m.Kind == "close" {
		return box.Render(textStyle.Bold(true).Render("Close the incognito chat?") + "\n\n" +
			mutedStyle.Width(56).Render(m.Notice) + "\n\n" +
			key("k", "keep it open") + "   " + key("x", "delete the files and close"))
	}
	if m.Kind == "trust" {
		return box.Render(textStyle.Bold(true).Render("Trust this workspace?") + "\n\n" +
			accentStyle.Render(shortPath(m.Workspace)) + "\n\n" +
			mutedStyle.Width(56).Render(m.Notice) + "\n\n" +
			key("t", "trust") + "   " + key("o", "this session only") + "   " + key("d", "don't trust"))
	}
	return box.Render(textStyle.Bold(true).Render("Approval required") + "\n\n" +
		key("y", "allow once") + "   " + key("a", "allow for session") + "   " + key("n", "deny") + "   " + key("q", "cancel goal"))
}
