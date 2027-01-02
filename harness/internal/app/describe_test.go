package app

import (
	"encoding/json"
	"errors"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/checkpoint"
	"github.com/angelrdavila/muxon/harness/internal/director"
	"github.com/angelrdavila/muxon/harness/internal/provider"
	"github.com/angelrdavila/muxon/harness/internal/secret/secrettest"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestDescribeTool(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, args  string
		ok          bool
		output      string
		title, want string
	}{
		{"read", `{"path":"a/main.go","start_line":1,"end_line":20}`, true, "\none\n\ntwo", "Read a/main.go:1-20", "4 lines"},
		{"read", `{"path":"empty.txt"}`, true, "", "Read empty.txt", "0 lines"},
		{"read", `{"path":"gone.go"}`, false, "open gone.go: no such file", "Read gone.go", "open gone.go: no such file"},
		{"search", `{"pattern":"func main","path":"cmd","glob":"*.go"}`, true, "cmd/a.go:3:func main\n", `Search "func main" in cmd (*.go)`, "1 match"},
		{"search", `{"pattern":"nope","path":"."}`, true, "", `Search "nope"`, "no matches"},
		{"list", `{}`, true, "a\nb", "List .", "2 entries"},
		{"repo-map", `{"path":"internal"}`, true, "a", "Repo map internal", "1 entry"},
		{"write", `{"content":"one\ntwo\n","path":"a.txt"}`, true, "wrote a.txt", "Write a.txt", "2 lines written"},
		{"patch", `{"path":"a.txt","diff":"x"}`, true, "patched a.txt (exact)", "Edit a.txt", "applied"},
		{"delete", `{"path":"a.txt"}`, true, "deleted a.txt", "Delete a.txt", "deleted a.txt"},
		{"shell", `{"argv":["make","all targets"]}`, true, "exit code 0\nbuilt", `Run make "all targets"`, "exit code 0 …"},
		{"process", `{"action":"start","name":"web","argv":["make","serve"]}`, true, "web is running\nready", "Start make serve", "web is running …"},
		{"process", `{"action":"stop","name":"web"}`, true, "web stopped", "Process stop web", "web stopped"},
		{"git", `{"action":"commit","message":"m","paths":["a","b"]}`, true, "ok", "Git commit a b", "ok"},
		{"skill", `{"name":"zorp"}`, true, "Loaded zorp. Follow it.", "Load skill zorp", "loaded"},
		{"skill", `{"name":"nope"}`, false, "unknown skill \"nope\"; the skills are: zorp", "Load skill nope", "unknown skill \"nope\"; the skills are: zorp"},
		{"preview", `{"path":"docs/zorp.html"}`, true, "The user has this page now: http://127.0.0.1:1/zorp/\nIt loads again.", "Preview docs/zorp.html", "shown"},
		{"preview", `{"path":"zorp.txt"}`, false, "preview \"zorp.txt\": the file does not exist", "Preview zorp.txt", "preview \"zorp.txt\": the file does not exist"},
		{"export", `{"path":"zorp.md","to":"docs/zorp.docx"}`, true, "wrote docs/zorp.docx (9.1 kB). Call preview", "Export zorp.md to docs/zorp.docx", "written"},
		{"export", `{"path":"zorp.md","to":"zorp.quux"}`, false, "muxon can write .pdf", "Export zorp.md to zorp.quux", "muxon can write .pdf"},
		{"todo", `{"action":"add","text":"write tests"}`, true, "added", "Todo add write tests", "added"},
		{"fetch", `{"url":"HTTPS://Docs.example/a b"}`, true, "Title: Guide\n\n# Start", "Read https://docs.example/a%20b", "Guide …"},
		{"fetch", `{"url":"http://localhost:3000","start":16384}`, true, "more", "Read on in http://localhost:3000", "more"},
		{"fetch", `{"url":"pаypal\u202e.example"}`, false, "give a whole address", `Read "p\u0430ypal\u202e.example"`, "give a whole address"},
		{"browser", `{"action":"open","url":"http://localhost:3000"}`, true, "Page: \"Home\" — http://localhost:3000/\nheading \"Hi\"", "Open http://localhost:3000", "\"Home\" — http://localhost:3000/"},
		{"browser", `{"action":"read"}`, true, "Page: http://localhost:3000/", "Read the page", "http://localhost:3000/"},
		{"browser", `{"action":"read","ref":"e7"}`, false, "e7 is not on this page", "Read the page from e7 on", "e7 is not on this page"},
		{"browser", `{"action":"find","text":"total"}`, true, "Page: x", `Find "total" on the page`, "x"},
		{"browser", `{"action":"click","ref":"e5"}`, true, "Clicked button \"Send\"\nPage: x", "Click e5", `Clicked button "Send"`},
		{"browser", `{"action":"type","ref":"e4","text":"hunter2"}`, true, "Typed into textbox \"Password\"\nPage: x", "Type into e4", `Typed into textbox "Password"`},
		{"browser", `{"action":"type","ref":"e4","text":"hunter2","key":"Enter"}`, true, "Typed", "Type into e4 and press Enter", "Typed"},
		{"browser", `{"action":"select","ref":"e6","text":"Large"}`, true, "Chose", `Choose "Large" in e6`, "Chose"},
		{"browser", `{"action":"press","key":"Control+K"}`, true, "Pressed", "Press Control+K", "Pressed"},
		{"browser", `{"action":"press","ref":"\u001be2","key":"Tab"}`, false, "no", `Press Tab on "\x1be2"`, "no"},
		{"browser", `{"action":"wait","text":"Ready"}`, false, "Waited for 20s\nPage: x", `Wait for "Ready" on the page`, "Waited for 20s …"},
		{"browser", `{"action":"back"}`, true, "Page: x", "Go back to the page before", "x"},
		{"browser", `{"action":"close"}`, true, "The browser is closed.", "Close the browser", "The browser is closed."},
		{"browser", `{"action":"fill","text":"hunter2"}`, false, "unknown action", "Browser fill", "unknown action"},
		{"browser", `{"action":"type","text":"hun`, false, "invalid args", "Browser", "invalid args"},
		{"web_search", `{"max_results":3,"query":"go modules"}`, true, "1. go.dev\n2. x", "Web search go modules", "1. go.dev …"},
		{"zorp__fetch-ticket", `{"deep":{"a":"b"},"empty":" ","ticket":"ZP-1\nmore"}`, true, "found", "Zorp fetch ticket ZP-1 …", "found"},
		{"éclair", `["not","an","object"]`, true, "", "Éclair", ""},
		{"zorp", `{"cut off`, false, "invalid args", "Zorp", "invalid args"},
		{"", ``, false, "unknown tool", "Unnamed tool", "unknown tool"},
	}
	for _, tt := range tests {
		t.Run(tt.name+" "+tt.title, func(t *testing.T) {
			res := tools.FormatResult(tt.name, true, tt.output, 0, 0)
			for _, output := range []string{res, tt.output} {
				call, shown := DescribeTool(director.ToolActivity{Name: tt.name, Args: json.RawMessage(tt.args), Done: true, OK: tt.ok, Output: output})
				if !shown || call.Title != tt.title {
					t.Errorf("title = %q, want %q", call.Title, tt.title)
				}
				if output == res && (call.Summary != tt.want || call.Text != tt.output) {
					t.Errorf("summary = %q, want %q; text = %q", call.Summary, tt.want, call.Text)
				}
			}
		})
	}
}

// TestTypedTextIsNotShown checks that what the model types into a page is shown nowhere,
// because it can be a password.
func TestTypedTextIsNotShown(t *testing.T) {
	t.Parallel()
	for args, want := range map[string]string{
		`{"action":"type","ref":"e4","text":"hunter2"}`: `{"action":"type","ref":"e4","text":"(not shown)"}`,
		`{"action":"fill","text":"hunter2"}`:            `{"action":"fill","text":"(not shown)"}`,
		`{"text":"hunter2"}`:                            `{"text":"(not shown)"}`,
		`{"action":"type","text":"hun`:                  ``,
		`{"action":"type","ref":"e4","Text":"hunter2"}`: `{"Text":"(not shown)","action":"type","ref":"e4"}`,
		`{"action":"type","value":"hunter2"}`:           `{"action":"type","value":"(not shown)"}`,
		`{"action":"click","ref":"e4"}`:                 `{"action":"click","ref":"e4"}`,
		`{"action":"find","text":"total"}`:              `{"action":"find","text":"total"}`,
	} {
		call, _ := DescribeTool(director.ToolActivity{Name: "browser", Args: json.RawMessage(args)})
		if string(call.Input) != want || strings.Contains(call.Title+call.Summary, "hun") {
			t.Errorf("%s: shown as %q with %s, want %s", args, call.Title, call.Input, want)
		}
	}
	args := `{"action":"add","text":"write tests"}`
	if call, _ := DescribeTool(director.ToolActivity{Name: "todo", Args: json.RawMessage(args)}); string(call.Input) != args {
		t.Errorf("arguments of another tool are shown as %s", call.Input)
	}
}

func TestDescribeToolLeavesOutQuestionsAndTheEnd(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"ask_user", "finish"} {
		if call, ok := DescribeTool(director.ToolActivity{Name: name}); ok {
			t.Errorf("%s = %+v, want it left out", name, call)
		}
	}
}

func TestDescribeRunningTool(t *testing.T) {
	t.Parallel()
	call, _ := DescribeTool(director.ToolActivity{Name: "read", Args: json.RawMessage(`{"path":"a.go"}`)})
	if call.Title != "Read a.go" || call.Summary != "" || call.Text != "" {
		t.Errorf("running call = %+v", call)
	}
}

func TestDescribeGroup(t *testing.T) {
	t.Parallel()
	read := func(path string, ok bool) ToolCall {
		args, err := json.Marshal(map[string]string{"path": path})
		if err != nil {
			t.Fatal(err)
		}
		call, _ := DescribeTool(director.ToolActivity{Name: "read", Args: args, Done: true, OK: ok})
		return call
	}
	calls := []ToolCall{read("a/one.go", true), read(filepath.Join("b", "two.go"), true), read("a/one.go", false), read("three.go", true), read("four.go", true), read("five.go", true)}
	title, summary := DescribeGroup(calls)
	if title != "Read 6 files" || summary != "1 failed · one.go · two.go · three.go · +2 more" {
		t.Errorf("DescribeGroup() = %q, %q", title, summary)
	}
	shell, _ := DescribeTool(director.ToolActivity{Name: "shell"})
	if !SameGroup(calls[0], calls[1]) || SameGroup(calls[0], shell) || SameGroup(shell, shell) {
		t.Error("only calls that read may be shown as one")
	}
}

func TestDescribeReply(t *testing.T) {
	t.Parallel()
	for want, reply := range map[string]provider.Delta{
		"":                     {},
		"thinking":             {Reasoning: "a"},
		"writing":              {Reasoning: "a", Text: "b"},
		"preparing web search": {Reasoning: "a", Text: "b", Tool: "web_search"},
	} {
		if got := DescribeReply(reply); got != want {
			t.Errorf("DescribeReply(%+v) = %q, want %q", reply, got, want)
		}
	}
}

func TestDescribeNextUndo(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		files, unsaved []string
		want           string
	}{
		{[]string{"a"}, nil, "This undoes only the last change, to a."},
		{[]string{"a", "b", "c"}, nil, "This undoes only the last change, to a, b and c."},
		{[]string{"a", "b", "c", "d"}, nil, "This undoes only the last change, to a, b, c and 1 more file."},
		{[]string{"a", "b", "c", "d", "e"}, []string{"f"}, "This undoes only the last change, to a, b, c and 2 more files.\nNot undone, because there is no earlier copy: f."},
		{nil, []string{"f", "g"}, "Not undone, because there is no earlier copy: f and g."},
	} {
		if got := DescribeNextUndo(tools.UndoResult{Restored: tt.files, Unsaved: tt.unsaved}); got != tt.want {
			t.Errorf("DescribeNextUndo(%v, %v) = %q, want %q", tt.files, tt.unsaved, got, tt.want)
		}
	}
}

func TestDescribeUndo(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name    string
		res     director.UndoResult
		err     error
		did     string
		problem string
	}{
		{"nothing", director.UndoResult{}, checkpoint.ErrNone, "nothing to undo", ""},
		{"failed", director.UndoResult{}, errors.New("zorp"), "", "undo failed: zorp"},
		{
			"kept",
			director.UndoResult{UndoResult: tools.UndoResult{Restored: []string{"a", "b"}, Kept: "old/1"}},
			nil,
			"undid changes to a, b|the undone versions are in old/1", "",
		},
		{
			"partly",
			director.UndoResult{UndoResult: tools.UndoResult{Restored: []string{"a"}, Unsaved: []string{"c"}}},
			nil,
			"undid changes to a", "not undone, because there is no earlier copy: c",
		},
	} {
		did, problem := DescribeUndo(tt.res, tt.err)
		if got := strings.Join(did, "|"); got != tt.did || problem != tt.problem {
			t.Errorf("%s: %q, %q, want %q, %q", tt.name, got, problem, tt.did, tt.problem)
		}
	}
}

func TestSecretOfACallIsNamed(t *testing.T) {
	secrettest.Use(t)
	secrettest.Add(t, "ZORP", "describe-value-zq31")
	for name, want := range map[string]string{"ZORP": "the secret ZORP", "hunter2": "a secret"} {
		call, _ := DescribeTool(director.ToolActivity{Name: "browser", Args: json.RawMessage(`{"action":"type","ref":"e4","secret":"` + name + `","key":"Enter"}`)})
		if call.Title != "Type "+want+" into e4 and press Enter" || string(call.Input) != `{"action":"type","key":"Enter","ref":"e4","secret":"`+want+`"}` {
			t.Errorf("%s: shown as %q with %s", name, call.Title, call.Input)
		}
	}
}
