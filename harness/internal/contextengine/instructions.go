package contextengine

import (
	"os"
	"path/filepath"

	"github.com/angelrdavila/muxon/harness/internal/config"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

var projectInstructionFiles = []string{
	"AGENTS.md",
	"CONVENTIONS.md",
	"CLAUDE.md",
	".cursorrules",
}

// noProjectNote tells the model what its tools work on when there is no project.
const noProjectNote = "This chat has no project. Your tools work in a folder of its own, which started empty and which the user can open. Do not look for a repository or for project files. Just answer when that is enough, and write files there when the user wants something made.\n\n"

// incognitoNote goes after noProjectNote, so that the model does not promise that files stay.
const incognitoNote = "This is an incognito chat: the folder and everything in it are deleted when the user closes the chat. Say so when you have made a file that the user may want to keep.\n\n"

// userInstructions returns the guidance that the user wrote for all projects, or "".
func userInstructions() string {
	home, err := config.MuxonHome()
	if err != nil {
		return ""
	}
	text, _ := os.ReadFile(filepath.Join(home, "AGENTS.md")) //nolint:gosec // G304: the user's own file in muxon's home folder
	return string(text)
}

// LoadProjectInstructions loads root project guidance per spec precedence.
func LoadProjectInstructions(workspaceRoot string, trusted bool) (string, error) {
	var parts []string
	if text := userInstructions(); text != "" {
		parts = append(parts, text)
	}
	for _, name := range projectInstructionFiles {
		p := filepath.Join(workspaceRoot, name)
		b, err := os.ReadFile(p)
		if err != nil {
			continue
		}
		body := string(b)
		if !trusted {
			body = tools.FormatResult("instructions", false, body, 0, 0)
		}
		parts = append(parts, body)
		break
	}
	if len(parts) == 0 {
		return "", nil
	}
	out := ""
	for i, p := range parts {
		if i > 0 {
			out += "\n\n"
		}
		out += p
	}
	return out, nil
}
