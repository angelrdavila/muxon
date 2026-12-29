package security

import (
	"errors"
	"fmt"
	"path"
	"strings"
)

var errShellString = errors.New("shell command strings are not allowed; run the program directly, with each word as its own argv item")

// CheckCommand rejects model commands that are never allowed: shell command
// strings, shell operators passed as arguments, and recursive deletes outside
// the workspace. It is a backstop behind the user's approval, not a sandbox.
func CheckCommand(argv []string) error {
	if len(argv) == 0 || strings.TrimSpace(argv[0]) == "" {
		return errors.New("argv must name a program")
	}
	for _, arg := range argv {
		switch arg {
		case "&&", "||", "|", ";", "&", ">", ">>", "<", "2>&1":
			return fmt.Errorf("%q does not work here because no shell is used; run one program per call", arg)
		}
	}
	program := strings.ToLower(path.Base(strings.ReplaceAll(argv[0], `\`, "/")))
	program = strings.TrimSuffix(program, ".exe")
	args := argv[1:]
	switch program {
	case "sh", "bash", "zsh", "dash", "ksh", "fish":
		for _, arg := range args {
			if strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.Contains(arg, "c") {
				return errShellString
			}
		}
	case "cmd":
		return errShellString
	case "powershell", "pwsh":
		if len(args) == 0 || !hasFold(args, "-file") {
			return errShellString
		}
	case "rm":
		return checkRemove(args)
	}
	return nil
}

func checkRemove(args []string) error {
	recursive := false
	for _, arg := range args {
		if arg == "--recursive" || (strings.HasPrefix(arg, "-") && !strings.HasPrefix(arg, "--") && strings.ContainsAny(arg, "rR")) {
			recursive = true
		}
	}
	if !recursive {
		return nil
	}
	for _, arg := range args {
		if strings.HasPrefix(arg, "-") {
			continue
		}
		clean := path.Clean(strings.ReplaceAll(arg, `\`, "/"))
		outside := clean == "." || clean == ".." || strings.HasPrefix(clean, "../") || strings.HasPrefix(clean, "/") ||
			strings.HasPrefix(clean, "~") || (len(clean) > 1 && clean[1] == ':')
		if outside {
			return fmt.Errorf("recursive delete of %q is not allowed", arg)
		}
	}
	return nil
}

func hasFold(items []string, want string) bool {
	for _, item := range items {
		if strings.EqualFold(item, want) {
			return true
		}
	}
	return false
}
