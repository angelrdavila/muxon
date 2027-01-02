package security

import (
	"encoding/json"
	"regexp"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/mask"
)

var (
	skPattern    = regexp.MustCompile(`sk-[A-Za-z0-9_-]{8,}`)
	apiKeyAssign = regexp.MustCompile(`(?i)([A-Z0-9_]*API_KEY)\s*=\s*[^\s]+`)
)

// RedactSecrets replaces the values of the user's secrets and what looks like another secret.
func RedactSecrets(s string) string { return redactLikely(mask.Text(s)) }

// RedactJSON is [RedactSecrets] for JSON.
func RedactJSON(raw json.RawMessage) json.RawMessage {
	return json.RawMessage(redactLikely(string(mask.JSON(raw))))
}

func redactLikely(s string) string {
	s = skPattern.ReplaceAllString(s, "sk-[REDACTED]")
	s = apiKeyAssign.ReplaceAllString(s, "$1=[REDACTED]")
	return s
}

var webAddress = regexp.MustCompile(`(?i)https?://[^\s"<>]+`)

// OnlySites shortens each web address in text to its site, for a log. The rest of an
// address can hold a secret, such as the one of a preview.
func OnlySites(text string) string {
	return webAddress.ReplaceAllStringFunc(text, func(address string) string {
		plain := strings.TrimRight(address, ".,:;")
		scheme, rest, _ := strings.Cut(plain, "://")
		if i := strings.IndexAny(rest, `/\?#`); i >= 0 {
			rest = rest[:i]
		}
		return scheme + "://" + rest[strings.LastIndexByte(rest, '@')+1:] + address[len(plain):]
	})
}

// RedactLines applies RedactSecrets per line.
func RedactLines(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = RedactSecrets(l)
	}
	return out
}

// TruncateBytes caps output length with a suffix note.
func TruncateBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return s[:max] + "\n...[truncated]"
}

// TruncateLines caps line count.
func TruncateLines(s string, maxLines int) string {
	lines := strings.Split(s, "\n")
	if len(lines) <= maxLines {
		return s
	}
	return strings.Join(lines[:maxLines], "\n") + "\n...[truncated]"
}
