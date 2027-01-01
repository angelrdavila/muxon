package impl

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/security"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/schema"
)

const maxReadLines = 400

type readTool struct{}

func NewRead() tools.Tool { return &readTool{} }

func (readTool) Name() string { return "read" }

func (readTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "read",
		Description: "Read a line range from a file",
		Parameters:  schema.FromStruct(readArgs{}),
	}
}

type readArgs struct {
	Path      string `json:"path" jsonschema:"required"`
	StartLine int    `json:"start_line" jsonschema:"required"`
	EndLine   int    `json:"end_line" jsonschema:"required"`
}

func (readTool) Run(ctx context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	_ = env.EnsureSecurity()
	var a readArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "read", "invalid read args"), nil
	}
	if env.Policy.DenyRead(a.Path) {
		return tools.Fail(env, "read", security.DenyReadMessage), nil
	}
	if a.EndLine < a.StartLine {
		return tools.Fail(env, "read", "end_line before start_line"), nil
	}
	if a.EndLine-a.StartLine+1 > maxReadLines {
		return tools.Fail(env, "read", fmt.Sprintf("max %d lines per read", maxReadLines)), nil
	}
	b, err := env.Workspace.ReadFile(a.Path)
	if err != nil {
		return tools.Fail(env, "read", err.Error()), nil
	}
	env.Workspace.NoteReadRange(a.Path, b, a.StartLine, a.EndLine)
	return tools.OK(env, "read", lineRange(string(b), a.StartLine, a.EndLine), 0, 0), nil
}

// lineRange returns the lines from first to last of text. It says what the model would
// otherwise not know: that more lines follow, or that there are none in this range.
func lineRange(text string, first, last int) string {
	lines := strings.Split(text, "\n")
	total := len(lines)
	if lines[total-1] == "" {
		total--
	}
	first = max(first, 1)
	last = max(last, first)
	switch {
	case total == 0:
		return "[The file is empty.]"
	case first > total:
		return fmt.Sprintf("[The file ends at line %d.]", total)
	case last < total:
		return fmt.Sprintf("%s\n[Lines %d to %d of %d. The rest starts at line %d.]",
			strings.Join(lines[first-1:last], "\n"), first, last, total, last+1)
	}
	return strings.Join(lines[first-1:min(last, len(lines))], "\n")
}
