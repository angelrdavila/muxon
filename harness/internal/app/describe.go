package app

import (
	"bytes"
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"path"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/secret"
	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// ToolCall is a tool call in plain words, without markup.
type ToolCall struct {
	director.ToolActivity
	// Title says what the call does, such as "Read main.go:1-20".
	Title string
	// Target is what it works on, short enough for a list of several calls.
	Target string
	// Input is the arguments to show, without what the model types into a page, because
	// that can be a password.
	Input json.RawMessage
	// Summary is the result in one line. It is empty while the call runs.
	Summary string
	// Text is the full result without the marks that muxon adds for the model.
	Text string
}

type toolArgs struct {
	Name      string   `json:"name"`
	Path      string   `json:"path"`
	To        string   `json:"to"`
	Pattern   string   `json:"pattern"`
	Glob      string   `json:"glob"`
	Action    string   `json:"action"`
	Text      string   `json:"text"`
	Content   string   `json:"content"`
	StartLine int      `json:"start_line"`
	EndLine   int      `json:"end_line"`
	Paths     []string `json:"paths"`
	Argv      []string `json:"argv"`
	URL       string   `json:"url"`
	Start     int      `json:"start"`
	Ref       string   `json:"ref"`
	Key       string   `json:"key"`
	Secrets   []string `json:"secrets"`
	Secret    string   `json:"secret"`
}

// DescribeTool puts a tool call in plain words. It returns false for the calls that
// a conversation shows in another way: a question and the end of a goal.
func DescribeTool(act director.ToolActivity) (ToolCall, bool) {
	if act.Name == "ask_user" || act.Name == "finish" {
		return ToolCall{}, false
	}
	var args toolArgs
	// A call whose arguments have another shape is described from what does fit.
	_ = json.Unmarshal(act.Args, &args)
	call := ToolCall{
		ToolActivity: act, Title: toolTitle(act, args), Target: path.Base(filepath.ToSlash(orDot(args.Path))), Input: toolInput(act, args),
	}
	if act.Name == "search" {
		call.Target = fmt.Sprintf("%q", args.Pattern)
	}
	if act.Done {
		call.Text = toolText(act.Output)
		call.Summary = toolSummary(act, args, call.Text)
		switch {
		case len(act.Images) == 0:
		case act.Name == "preview":
			call.Summary += unseenNote(act.Unseen)
		default:
			call.Summary = describePicture(act.Images, act.Unseen)
		}
	}
	return call, true
}

func toolTitle(act director.ToolActivity, a toolArgs) string {
	switch act.Name {
	case "read":
		if a.StartLine > 0 && a.EndLine > 0 {
			return fmt.Sprintf("Read %s:%d-%d", a.Path, a.StartLine, a.EndLine)
		}
		return "Read " + a.Path
	case "search":
		title := fmt.Sprintf("Search %q", a.Pattern)
		if a.Path != "" && a.Path != "." {
			title += " in " + a.Path
		}
		if a.Glob != "" {
			title += " (" + a.Glob + ")"
		}
		return title
	case "list":
		return "List " + orDot(a.Path)
	case "repo-map":
		return "Repo map " + orDot(a.Path)
	case "patch":
		return "Edit " + a.Path
	case "export":
		return words("Export", a.Path, "to", a.To)
	case "shell":
		return "Run " + tools.FormatCommand(a.Argv) + withSecrets(a.Secrets)
	case "fetch":
		if a.Start > 0 {
			return "Read on in " + webAddress(a.URL)
		}
		return "Read " + webAddress(a.URL)
	case "process":
		if a.Action == "start" {
			return "Start " + tools.FormatCommand(a.Argv) + withSecrets(a.Secrets)
		}
		return words(toolName(act.Name), a.Action, a.Name)
	case "browser":
		return browserTitle(a)
	case "skill":
		return words("Load skill", firstLine(a.Name))
	case "git":
		return words("Git", a.Action, strings.Join(a.Paths, " "))
	case "todo", "checkpoint":
		return words(toolName(act.Name), a.Action, a.Text, a.Path)
	default:
		return words(toolName(act.Name), cmp.Or(firstLine(a.Path), firstArgument(act.Args)))
	}
}

func withSecrets(names []string) string {
	if len(names) == 0 {
		return ""
	}
	return " with " + tools.FormatCommand(names)
}

func browserTitle(a toolArgs) string {
	ref, key := tools.FormatCommand([]string{a.Ref}), tools.FormatCommand([]string{a.Key})
	switch a.Action {
	case "open":
		return "Open " + webAddress(a.URL)
	case "read":
		if a.Ref != "" {
			return "Read the page from " + ref + " on"
		}
		return "Read the page"
	case "find":
		return fmt.Sprintf("Find %q on the page", a.Text)
	case "click":
		return "Click " + ref
	case "type":
		title := "Type into " + ref
		if a.Secret != "" {
			title = "Type " + knownSecret(a.Secret) + " into " + ref
		}
		if a.Key != "" {
			title += " and press " + key
		}
		return title
	case "select":
		return fmt.Sprintf("Choose %q in %s", a.Text, ref)
	case "press":
		if a.Ref != "" {
			return "Press " + key + " on " + ref
		}
		return "Press " + key
	case "wait":
		return fmt.Sprintf("Wait for %q on the page", a.Text)
	case "screenshot":
		if a.Ref != "" {
			return "Take a picture of the page at " + ref
		}
		return "Take a picture of the page"
	case "back":
		return "Go back to the page before"
	case "close":
		return "Close the browser"
	}
	return words("Browser", a.Action)
}

// knownSecret names a secret of the user. Anything else can be a password that the model gave as
// the name of one, so it is not shown.
func knownSecret(name string) string {
	s, err := secret.Find(name)
	if err != nil {
		return "a secret"
	}
	return "the secret " + s.Name
}

// toolInput returns the arguments of a call, without what the model types into a page.
// Which field gets the text is not known yet, and the model can give it a wrong name, so
// only what can't be the text is shown.
func toolInput(act director.ToolActivity, a toolArgs) json.RawMessage {
	if act.Name != "browser" || slices.Contains([]string{"find", "select", "wait"}, a.Action) {
		return act.Args
	}
	var fields map[string]any
	if json.Unmarshal(act.Args, &fields) != nil {
		return nil
	}
	for name := range fields {
		if !slices.Contains([]string{"action", "url", "ref", "key"}, name) {
			fields[name] = "(not shown)"
		}
	}
	if a.Secret != "" {
		fields["secret"] = knownSecret(a.Secret)
	}
	shown, err := json.Marshal(fields)
	if err != nil {
		return nil
	}
	return shown
}

// webAddress shows an address that the model gave the way the user is asked about it.
func webAddress(raw string) string {
	if address, err := security.ParseAddress(raw); err == nil {
		return address.String()
	}
	return strconv.QuoteToASCII(raw)
}

func toolSummary(act director.ToolActivity, a toolArgs, text string) string {
	if !act.OK {
		return firstLine(text)
	}
	switch act.Name {
	case "read":
		return plural(countLines(text), "line", "lines")
	case "search":
		if text == "" {
			return "no matches"
		}
		return plural(countLines(text), "match", "matches")
	case "list", "repo-map":
		return plural(countLines(text), "entry", "entries")
	case "write":
		return plural(countLines(a.Content), "line", "lines") + " written"
	case "patch":
		return "applied"
	case "fetch":
		title, _ := strings.CutPrefix(firstLine(text), "Title: ")
		return title
	case "browser":
		line, _, _ := strings.Cut(text, "\n")
		return strings.TrimPrefix(line, "Page: ")
	case "skill":
		return "loaded"
	case "preview":
		return "shown"
	case "export":
		return "written"
	default:
		return firstLine(text)
	}
}

var toolGroups = map[string][2]string{
	"read":     {"Read", "files"},
	"search":   {"Searched", "patterns"},
	"list":     {"Listed", "directories"},
	"repo-map": {"Mapped", "paths"},
}

// SameGroup reports whether two calls in a row can be shown as one with
// [DescribeGroup]. Only calls that change nothing can.
func SameGroup(a, b ToolCall) bool {
	_, ok := toolGroups[a.Name]
	return ok && a.Name == b.Name
}

// DescribeGroup describes calls of the same group as one, such as "Read 3 files".
func DescribeGroup(calls []ToolCall) (title, summary string) {
	failed := 0
	var targets []string
	for _, call := range calls {
		if call.Done && !call.OK {
			failed++
		}
		if !slices.Contains(targets, call.Target) {
			targets = append(targets, call.Target)
		}
	}
	const shown = 3
	if more := len(targets) - shown; more > 0 {
		targets = append(targets[:shown], fmt.Sprintf("+%d more", more))
	}
	if failed > 0 {
		targets = append([]string{fmt.Sprintf("%d failed", failed)}, targets...)
	}
	group := toolGroups[calls[0].Name]
	return fmt.Sprintf("%s %d %s", group[0], len(calls), group[1]), strings.Join(targets, " · ")
}

// DescribeReply says in a word or two what the model is doing in an unfinished reply.
func DescribeReply(reply provider.Delta) string {
	switch {
	case reply.Tool != "":
		return "preparing " + strings.ToLower(toolName(reply.Tool))
	case reply.Text != "":
		return "writing"
	case reply.Reasoning != "":
		return "thinking"
	default:
		return ""
	}
}

// toolName turns the name of any tool into words: "web_search" is "Web search".
func toolName(name string) string {
	name = strings.Join(strings.FieldsFunc(name, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsDigit(r) }), " ")
	if name == "" {
		return "Unnamed tool"
	}
	first, size := utf8.DecodeRuneInString(name)
	return string(unicode.ToUpper(first)) + name[size:]
}

// firstArgument is the first text among the arguments of a tool, in the order the
// model wrote them. It is usually what the tool works on.
func firstArgument(args json.RawMessage) string {
	dec := json.NewDecoder(bytes.NewReader(args))
	if start, err := dec.Token(); err != nil || start != json.Delim('{') {
		return ""
	}
	for dec.More() {
		if _, err := dec.Token(); err != nil {
			return ""
		}
		var value any
		if err := dec.Decode(&value); err != nil {
			return ""
		}
		if text, ok := value.(string); ok && strings.TrimSpace(text) != "" {
			return firstLine(text)
		}
	}
	return ""
}

func toolText(output string) string {
	_, body, ok := strings.Cut(output, "\n")
	if !ok || !strings.HasPrefix(output, "<tool_result ") {
		return strings.TrimSpace(output)
	}
	if end := strings.LastIndex(body, "</tool_result>"); end >= 0 {
		body = body[:end]
	}
	return strings.TrimSuffix(body, "\n")
}

// maxNamed is how many files [DescribeNextUndo] names.
const maxNamed = 3

// DescribeNextUndo says what [Session.Undo] would do, in a line or two, for a question before
// it does. next is from [Session.NextUndo].
func DescribeNextUndo(next tools.UndoResult) string {
	var lines []string
	if len(next.Restored) > 0 {
		lines = append(lines, "This undoes only the last change, to "+nameSome(next.Restored)+".")
	}
	if len(next.Unsaved) > 0 {
		lines = append(lines, "Not undone, because there is no earlier copy: "+nameSome(next.Unsaved)+".")
	}
	return strings.Join(lines, "\n")
}

// nameSome lists names, and only counts those after the first few.
func nameSome(names []string) string {
	last := "and " + names[len(names)-1]
	switch more := len(names) - maxNamed; {
	case len(names) == 1:
		return names[0]
	case more == 1:
		names, last = names[:maxNamed+1], "and 1 more file"
	case more > 1:
		names, last = names[:maxNamed+1], fmt.Sprintf("and %d more files", more)
	}
	return strings.Join(names[:len(names)-1], ", ") + " " + last
}

// DescribeUndo says what [Session.Undo] did, a line for each fact, and what went
// wrong, which is empty when nothing did.
func DescribeUndo(res director.UndoResult, err error) (did []string, problem string) {
	if errors.Is(err, checkpoint.ErrNone) {
		return []string{"nothing to undo"}, ""
	}
	if err != nil {
		return nil, "undo failed: " + err.Error()
	}
	if len(res.Restored) > 0 {
		did = append(did, "undid changes to "+strings.Join(res.Restored, ", "))
	}
	if res.Kept != "" {
		did = append(did, "the undone versions are in "+res.Kept)
	}
	if len(res.Unsaved) > 0 {
		problem = "not undone, because there is no earlier copy: " + strings.Join(res.Unsaved, ", ")
	}
	return did, problem
}

func words(parts ...string) string {
	return strings.Join(slices.DeleteFunc(parts, func(s string) bool { return s == "" }), " ")
}

func orDot(p string) string {
	if p == "" {
		return "."
	}
	return p
}

func countLines(s string) int {
	s = strings.TrimRight(s, "\n")
	if s == "" {
		return 0
	}
	return strings.Count(s, "\n") + 1
}

func firstLine(s string) string {
	line, _, more := strings.Cut(strings.TrimSpace(s), "\n")
	if more {
		return strings.TrimSpace(line) + " …"
	}
	return line
}

func plural(n int, one, many string) string {
	if n == 1 {
		return "1 " + one
	}
	return fmt.Sprintf("%d %s", n, many)
}
