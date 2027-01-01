package toolcall

import (
	"bytes"
	"encoding/json"
	"strconv"
	"strings"

	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/schema"
)

// SalvageResult is a recovered tool call from text.
type SalvageResult struct {
	Call     provider.ToolCall
	Salvaged bool
	Step     string
}

// SalvageText returns the first top-level JSON object in text that parses and
// has every argument the spec requires.
func SalvageText(text string, toolName string, spec tools.Spec) (SalvageResult, error) {
	var out json.RawMessage
	err := firstObject(StripReasoning(text), func(raw string, args map[string]interface{}) error {
		coerceTypes(args, spec.Parameters)
		b, err := json.Marshal(args)
		if err != nil {
			return err
		}
		if err := schema.ValidateRequired(b, spec.Parameters); err != nil {
			return err
		}
		out = b
		return nil
	})
	if err != nil {
		return SalvageResult{}, err
	}
	return SalvageResult{
		Call: provider.ToolCall{
			ID:        "salvaged",
			Name:      toolName,
			Arguments: out,
		},
		Salvaged: true,
		Step:     "syntax",
	}, nil
}

// SalvageStep1 picks the tool name from the first {"tool":"..."} object that
// names an allowed tool.
func SalvageStep1(text string, allowed map[string]tools.Spec) (string, json.RawMessage, error) {
	var name string
	var out json.RawMessage
	err := firstObject(StripReasoning(text), func(raw string, args map[string]interface{}) error {
		tool, _ := args["tool"].(string)
		if _, ok := allowed[tool]; !ok {
			return errNoCall
		}
		name, out = tool, json.RawMessage(raw)
		return nil
	})
	return name, out, err
}

// firstObject calls use with each top-level JSON object in text until use
// accepts one. It returns the last error when none is accepted.
func firstObject(text string, use func(raw string, args map[string]interface{}) error) error {
	var last error = errNoCall
	for {
		start := strings.IndexByte(text, '{')
		if start < 0 {
			return last
		}
		text = text[start:]
		raw, size := cutObject(text)
		var args map[string]interface{}
		if size == 0 || json.Unmarshal([]byte(raw), &args) != nil {
			text = text[1:]
			continue
		}
		err := use(raw, args)
		if err == nil {
			return nil
		}
		last = err
		text = text[size:]
	}
}

// cutObject returns the balanced object at the start of s without trailing
// commas, and its length in s. The length is 0 when the object never closes.
func cutObject(s string) (string, int) {
	var out []byte
	depth := 0
	inString := false
	for i := 0; i < len(s); i++ {
		c := s[i]
		if inString {
			out = append(out, c)
			switch c {
			case '\\':
				if i+1 < len(s) {
					i++
					out = append(out, s[i])
				}
			case '"':
				inString = false
			}
			continue
		}
		switch c {
		case '"':
			inString = true
		case '{', '[':
			depth++
		case '}', ']':
			out = trimTrailingComma(out)
			depth--
		}
		out = append(out, c)
		if depth == 0 {
			return string(out), i + 1
		}
	}
	return "", 0
}

func trimTrailingComma(b []byte) []byte {
	trimmed := bytes.TrimRight(b, " \t\r\n")
	if bytes.HasSuffix(trimmed, []byte(",")) {
		return trimmed[:len(trimmed)-1]
	}
	return b
}

func coerceTypes(args map[string]interface{}, params json.RawMessage) {
	var sm map[string]interface{}
	if err := json.Unmarshal(params, &sm); err != nil {
		return
	}
	props, _ := sm["properties"].(map[string]interface{})
	for k, v := range args {
		if sv, ok := v.(string); ok {
			p, _ := props[k].(map[string]interface{})
			if p != nil && p["type"] == "integer" {
				if n, err := strconv.Atoi(sv); err == nil {
					args[k] = n
				}
			}
		}
	}
}

var errNoCall = &salvageErr{"no tool call found"}

type salvageErr struct{ msg string }

func (e *salvageErr) Error() string { return e.msg }
