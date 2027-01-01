package toolcall_test

import (
	"encoding/json"
	"reflect"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/toolcall"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

var hiddenWrite = tools.Spec{
	Name:       "write",
	Parameters: json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"content":{"type":"string"},"mode":{"type":"integer"}},"required":["path","content"]}`),
}

func TestHiddenSalvageText(t *testing.T) {
	args := func(content string) map[string]any { return map[string]any{"path": "a", "content": content} }
	tests := []struct {
		name, text string
		want       map[string]any
	}{
		{"closing brace first", `Here: {"path":"a","content":"} else {"} ok`, args("} else {")},
		{"prose after a bare object", `{"path":"a","content":"hi"} Let me know if that works!`, args("hi")},
		{"trailing commas in code stay", `{"path":"a","content":"x := []int{1, 2,}\ny := f(a,]"}`, args("x := []int{1, 2,}\ny := f(a,]")},
		{"trailing comma outside, code inside", `{"path":"a","content":"T{1,}",}`, args("T{1,}")},
		{"escaped quotes", `ok {"path":"a","content":"say \"{\" and \\"} done`, args(`say "{" and \`)},
		{"braces in the prose", `Using {braces} and {"a": 1} first. {"path":"a","content":"hi"}`, args("hi")},
		{"unclosed brace in the prose", `if x { then: {"path":"a","content":"hi"}`, args("hi")},
		{"fence holding a fence", "```json\n{\"path\":\"a\",\"content\":\"```sh\\nls\\n```\"}\n```", args("```sh\nls\n```")},
		{"other fence first", "```sh\nls\n```\nthen\n```json\n{\"path\":\"a\",\"content\":\"hi\"}\n```", args("hi")},
		{"reasoning first", `<think>{"path":"no","content":"no"}</think>{"path":"a","content":"hi"}`, args("hi")},
		{"first usable wins", `{"path":"x"} {"path":"a","content":"1"} {"path":"b","content":"2"}`, args("1")},
		{"integer coerced", `{"path":"a","content":"12","mode":"12",}`, map[string]any{"path": "a", "content": "12", "mode": float64(12)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			res, err := toolcall.SalvageText(tt.text, "write", hiddenWrite)
			if err != nil {
				t.Fatal(err)
			}
			var got map[string]any
			if err := json.Unmarshal(res.Call.Arguments, &got); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("arguments = %v, want %v", got, tt.want)
			}
			if !res.Salvaged || res.Call.Name != "write" {
				t.Errorf("salvaged = %t, name = %q", res.Salvaged, res.Call.Name)
			}
		})
	}
}

func TestHiddenSalvageTextRejects(t *testing.T) {
	for name, text := range map[string]string{
		"nothing":          "no call here",
		"missing argument": `{"path":"a"} and that's all`,
		"nested object":    `{"arguments":{"path":"a","content":"hi"}}`,
		"object in string": `{"note":"{\"path\":\"a\",\"content\":\"hi\"}"}`,
	} {
		if res, err := toolcall.SalvageText(text, "write", hiddenWrite); err == nil {
			t.Errorf("%s: salvaged %s", name, res.Call.Arguments)
		}
	}
}

func TestHiddenSalvageStep1(t *testing.T) {
	allowed := map[string]tools.Spec{"write": hiddenWrite, "read": {Name: "read"}}
	for text, want := range map[string]string{
		`I'll use {this}: {"tool":"write"} next`:                           "write",
		`{"tool":"shell"} is off, so {"tool":"read",}`:                     "read",
		"```json\n{\"why\":\"needs ``` fences {\",\"tool\":\"read\"}\n```": "read",
	} {
		got, _, err := toolcall.SalvageStep1(text, allowed)
		if err != nil || got != want {
			t.Errorf("SalvageStep1(%q) = %q, %v, want %q", text, got, err, want)
		}
	}
	if got, _, err := toolcall.SalvageStep1(`{"next":{"tool":"read"}}`, allowed); err == nil {
		t.Errorf("nested tool accepted: %q", got)
	}
}
