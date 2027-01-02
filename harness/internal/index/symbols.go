package index

import (
	"path"
	"regexp"
	"slices"
	"strings"
)

// maxLineBytes skips minified code and embedded data.
const maxLineBytes = 400

const modifiers = `(?:(?:export|default|declare|public|private|protected|internal|fileprivate|open|static|final|abstract|sealed|partial|virtual|override|async|inline|const|constexpr|unsafe|extern|pub(?:\([^)]*\))?|data|case|suspend|local|readonly|native|synchronized|mutating|typedef|template\s*<[^>]*>|@\w+(?:\([^)]*\))?)\s+)*`

var definitionKeywords = []string{
	"func", "function", "fun", "fn", "def", "defp", "defmodule", "defmacro", "sub", "proc", "procedure", "class", "struct",
	"enum", "union", "interface", "trait", "protocol", "impl", "module", "namespace", "object", "record", "type", "extension",
	"actor", "mixin", "macro_rules!", "contract", "service", "message",
}

// The patterns describe how languages in general introduce a name, instead of
// parsing any one of them. They miss unusual styles and now and then list a line
// that is not a definition. That is fine for a map that only tells the model where
// to look, and it works for languages nobody thought of.
var (
	// keywordDefinition is a keyword and a name: "def run(", "class A:", "type T struct".
	keywordDefinition = regexp.MustCompile(`^\s*` + modifiers +
		`(` + strings.Join(definitionKeywords, "|") + `)(?:\*|<[^>]*>|\s+class)?\s+` +
		`(?:\([^)]*\)\s*)?([\p{L}_$][\p{L}\p{N}_$]*(?:(?:::|[.\\])[\p{L}_$][\p{L}\p{N}_$]*)*[?!]?)\s*(.*)$`)
	// assignedFunction is a function stored in a name: "const run = async (", "run = lambda".
	assignedFunction = regexp.MustCompile(`^\s*` + modifiers + `(?:const|let|var|val)?\s*([\p{L}_$][\p{L}\p{N}_$]*)\s*(?::[^=]+)?=\s*(?:async\s+)?(?:function\b|lambda\b|fn\b|fun\b|\([^()]*\)\s*(?::[^=]+)?=>|[\p{L}_$][\p{L}\p{N}_$]*\s*=>)`)
	// typedFunction is a return type, a name and parameters: "public int run(int a) {".
	// Prose has a space before a parenthesis, so the name must touch it.
	typedFunction = regexp.MustCompile(`^\s*` + modifiers + `[\p{L}_][\p{L}\p{N}_:.<>,\[\]?*&]*(?:\s+[\p{L}_*&][\p{L}\p{N}_:.<>,\[\]?*&]*)*[\s*&]+([\p{L}_~][\p{L}\p{N}_:~]*)\([^;]*$`)
	// signature is a name and its type on a line of their own: "run :: Int -> Int".
	signature = regexp.MustCompile(`^([\p{Ll}_][\p{L}\p{N}_']*)\s*::\s*\S`)
	// bareFunction is a name, parameters and a brace: "run() {".
	bareFunction = regexp.MustCompile(`^\s*` + modifiers + `([\p{L}_$][\p{L}\p{N}_$-]*)\s*\([^()]*\)\s*(?::[^{;]*)?\{\s*$`)
)

// definitionTail is what may follow the name of a keyword definition. In prose,
// such as "class of problems", another word follows.
var definitionTail = regexp.MustCompile(`^(?:$|[({\[:<=;,|]|//|#|(?:extends|implements|with|where|for|is|as|do|begin|struct|interface|func|map|chan|enum|union|returns|throws|permits|derives|final|override|over|under)\b)`)

// statementWords start lines that look like typedFunction but call something.
var statementWords = []string{
	"return", "if", "else", "elif", "for", "foreach", "while", "switch", "case", "match", "when", "until", "unless",
	"catch", "throw", "raise", "new", "delete", "await", "yield", "go", "defer", "do", "try", "assert", "print", "echo",
	"in", "not", "and", "or", "is", "import", "from", "using", "use", "include", "require", "package", "goto", "select",
	"let", "var", "val", "const", "with", "sizeof", "typeof", "then", "end",
}

// proseExtensions are documents. Code samples in them define nothing.
var proseExtensions = []string{".md", ".mdx", ".markdown", ".rst", ".adoc", ".txt", ".org"}

func isProse(rel string) bool {
	return slices.Contains(proseExtensions, strings.ToLower(path.Ext(rel)))
}

func extractSymbols(rel, content string) []Symbol {
	if isProse(rel) {
		return nil
	}
	var out []Symbol
	seen := map[string]bool{}
	lines := strings.Split(strings.ReplaceAll(content, "\r\n", "\n"), "\n")
	for i, line := range lines {
		if len(line) > maxLineBytes {
			continue
		}
		next := ""
		if i+1 < len(lines) {
			next = strings.TrimSpace(lines[i+1])
		}
		name := definedName(line, next)
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		out = append(out, Symbol{Path: rel, Name: name, Line: i + 1})
	}
	return out
}

// definedName returns the name that line defines, or "". The next line tells
// "int run(int a)" with its brace below from a call. The checks before each
// pattern only save time: most lines define nothing.
func definedName(line, next string) string {
	line = strings.TrimRight(line, " \t")
	if line == "" || !strings.ContainsAny(line, " \t(") {
		return ""
	}
	if hasDefinitionKeyword(line) {
		if m := keywordDefinition.FindStringSubmatch(line); m != nil {
			keyword, name, tail := m[1], m[2], m[3]
			known := definitionTail.MatchString(tail) || keyword == "type" && len(strings.Fields(tail)) == 1
			if known && !slices.Contains(statementWords, name) {
				return name
			}
			return ""
		}
	}
	var name string
	switch {
	case strings.Contains(line, "="):
		name = submatch(assignedFunction, line)
	case strings.Contains(line, "::"):
		name = submatch(signature, line)
	}
	if name == "" && strings.HasSuffix(line, "{") && strings.Contains(line, "(") {
		name = submatch(bareFunction, line)
	}
	if name == "" && strings.Contains(line, "(") && opensBody(line, next) && !slices.Contains(statementWords, firstWord(line)) {
		name = submatch(typedFunction, line)
	}
	if slices.Contains(statementWords, name) {
		return ""
	}
	return name
}

func submatch(pattern *regexp.Regexp, line string) string {
	if m := pattern.FindStringSubmatch(line); m != nil {
		return m[1]
	}
	return ""
}

func firstWord(line string) string {
	first, _, _ := strings.Cut(strings.TrimSpace(line), " ")
	return first
}

func hasDefinitionKeyword(line string) bool {
	for _, word := range strings.Fields(line) {
		word = strings.TrimRight(word, "*")
		word, _, _ = strings.Cut(word, "<")
		if slices.Contains(definitionKeywords, word) {
			return true
		}
	}
	return false
}

func opensBody(line, next string) bool {
	for _, end := range []string{"{", "(", ","} {
		if strings.HasSuffix(line, end) {
			return true
		}
	}
	return strings.HasPrefix(next, "{")
}
