package tui

import (
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

// Slash is a parsed interactive command.
type Slash struct {
	Name string
	Rest string
}

// ParseSlash reports whether line is a known slash command.
// Unknown /foo is not a command so it can be sent as a goal.
func ParseSlash(line string) (Slash, bool) {
	line = strings.TrimSpace(line)
	if !strings.HasPrefix(line, "/") {
		return Slash{}, false
	}
	fields := strings.SplitN(line, " ", 2)
	name := strings.TrimPrefix(fields[0], "/")
	rest := ""
	if len(fields) == 2 {
		rest = fields[1]
	}
	switch name {
	case "provider", "connect":
		return Slash{Name: "providers", Rest: rest}, true
	case "models":
		return Slash{Name: "model", Rest: rest}, true
	case "id":
		return Slash{Name: "session", Rest: rest}, true
	case "ps":
		return Slash{Name: "processes", Rest: rest}, true
	case "documents":
		return Slash{Name: "docs", Rest: rest}, true
	case "screenshot":
		return Slash{Name: "picture", Rest: rest}, true
	case "voice":
		return Slash{Name: "dictate", Rest: rest}, true
	case "quit":
		return Slash{Name: "exit", Rest: rest}, true
	case "help", "abort", "undo", "escalate", "continue", "cost", "session", "clear", "providers", "trust", "auto", "model", "design", "preview", "docs", "picture", "paste", "dictate", "processes", "exit":
		return Slash{Name: name, Rest: rest}, true
	default:
		return Slash{}, false
	}
}

// HelpText lists the slash commands with one-line descriptions.
func HelpText() string {
	rows := make([]string, len(commandDocs))
	for i, c := range commandDocs {
		rows[i] = padRight(c.name, 12) + c.desc
	}
	if c, err := app.FileProvider(); err == nil {
		rows = append(rows, "", "To run a model on this computer: /providers "+c.ID+" and "+app.SourceHint+".")
	}
	rows = append(rows, "", "To show the model a picture, copy it and press ctrl+v, or alt+v where the terminal keeps ctrl+v for",
		"itself, or type /paste. You can also drop a picture here, or write its full path.")
	rows = append(rows, "", "To speak instead of typing, press "+dictationKey+". muxon writes what you say into the prompt, and nothing leaves this computer.")
	return strings.Join(rows, "\n")
}
