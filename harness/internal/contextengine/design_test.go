package contextengine

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

// put writes a file below root, with the folders that it needs.
func put(t *testing.T, root, name, text string) {
	t.Helper()
	path := filepath.Join(root, filepath.FromSlash(name))
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestFindDesign(t *testing.T) {
	const named = "[design]\nfile = 'docs/look and feel.md'\n"
	for _, tt := range []struct {
		name      string
		files     map[string]string
		user      string
		untrusted bool
		want      Design
		err       string
	}{
		{name: "no file", want: Design{Path: "DESIGN.md"}},
		{name: "a file", files: map[string]string{"DESIGN.md": "x"}, want: Design{"DESIGN.md", true}},
		{name: "the project names another", files: map[string]string{"DESIGN.md": "x", "muxon.toml": named, "docs/look and feel.md": "x"}, want: Design{"docs/look and feel.md", true}},
		{name: "the other is not there yet", files: map[string]string{"DESIGN.md": "x", "muxon.toml": named}, want: Design{"docs/look and feel.md", false}},
		{name: "the path is cleaned", files: map[string]string{"muxon.toml": "[design]\nfile = ' ./docs//zorp.md '\n"}, want: Design{"docs/zorp.md", false}},
		{name: "the user names another", user: named, files: map[string]string{"docs/look and feel.md": "x"}, want: Design{"docs/look and feel.md", true}},
		{name: "the project wins over the user", user: named, files: map[string]string{"muxon.toml": "[design]\nfile = 'zorp.md'\n"}, want: Design{"zorp.md", false}},
		{name: "an untrusted project names another", untrusted: true, files: map[string]string{"DESIGN.md": "x", "muxon.toml": named}, want: Design{"DESIGN.md", true}},
		{name: "the user's setting in an untrusted project", untrusted: true, user: named, want: Design{"docs/look and feel.md", false}},
		{name: "a path that leads out", files: map[string]string{"DESIGN.md": "x", "muxon.toml": "[design]\nfile = 'docs/../../zorp.md'\n"}, want: Design{"DESIGN.md", true}, err: "[design] file: path escapes workspace: docs/../../zorp.md"},
		{name: "an absolute path", files: map[string]string{"muxon.toml": "[design]\nfile = '/zorp.md'\n"}, want: Design{"DESIGN.md", false}, err: "absolute path is not allowed: /zorp.md"},
		{name: "a secret file", files: map[string]string{"muxon.toml": "[design]\nfile = 'app/.env'\n", "app/.env": "x"}, want: Design{"DESIGN.md", false}, err: "app/.env: path is on the secret deny list"},
		{name: "a folder", files: map[string]string{"muxon.toml": "[design]\nfile = 'docs'\n", "docs/a.md": "x"}, want: Design{"DESIGN.md", false}, err: "[design] file: docs is not a file"},
		{name: "a folder with the usual name", files: map[string]string{"DESIGN.md/a.md": "x"}, want: Design{"DESIGN.md", false}, err: "DESIGN.md is not a file"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			home, root := t.TempDir(), t.TempDir()
			t.Setenv("MUXON_HOME", home)
			put(t, home, "config.toml", tt.user)
			for name, text := range tt.files {
				put(t, root, name, text)
			}
			got, err := FindDesign(root, !tt.untrusted)
			if got != tt.want || (err == nil) != (tt.err == "") || err != nil && !strings.Contains(err.Error(), tt.err) {
				t.Errorf("FindDesign() = %+v, %v, want %+v, %q", got, err, tt.want, tt.err)
			}
		})
	}
}

func TestDesignFileBehindALink(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	outside := t.TempDir()
	put(t, outside, "look.md", "x")
	for _, tt := range []struct {
		name, link, to, setting string
		want                    Design
		out                     bool
	}{
		{"a file outside", "look.md", filepath.Join(outside, "look.md"), "look.md", Design{"DESIGN.md", false}, true},
		{"a folder outside", "docs", outside, "docs/look.md", Design{"DESIGN.md", false}, true},
		{"a new file in a folder outside", "docs", outside, "docs/new.md", Design{"DESIGN.md", false}, true},
		{"the usual name", "DESIGN.md", filepath.Join(outside, "look.md"), "", Design{"DESIGN.md", false}, true},
		{"a file inside", "DESIGN.md", "inside.md", "", Design{"DESIGN.md", true}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			put(t, root, "inside.md", "x")
			put(t, root, "muxon.toml", "[design]\nfile = '"+tt.setting+"'\n")
			if err := os.Symlink(tt.to, filepath.Join(root, tt.link)); err != nil {
				t.Skip("no links here:", err)
			}
			got, err := FindDesign(root, true)
			if got != tt.want || (err != nil) != tt.out || tt.out && !strings.Contains(err.Error(), "path escapes workspace through symlink") {
				t.Errorf("FindDesign() = %+v, %v, want %+v, refused %t", got, err, tt.want, tt.out)
			}
		})
	}
}

func TestDesignNote(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	root := t.TempDir()
	put(t, root, "AGENTS.md", strings.Repeat("Zorp every part. ", 2000))
	for _, window := range []int{4096, 32768, 200_000} {
		in := TurnInput{
			Goal: "mock it up", ToolProtocol: "native", ContextWindow: window, WorkspaceRoot: root, Trusted: true,
			ToolSpecs: []tools.Spec{{Name: "read", Description: "read"}},
		}
		without := BuildTurn(in)
		in.DesignFile = "docs/DESIGN.md"
		with := BuildTurn(in)
		const note = "docs/DESIGN.md says how this project looks. Read it before you change or mock up something that the user sees."
		if system := with.Messages[0].Content; strings.Count(system, note) != 1 || !strings.Contains(system, "Zorp every part.") {
			t.Errorf("window %d: the prompt lacks the note or the instructions:\n%s", window, system)
		}
		if grown := len(with.Messages[0].Content) - len(without.Messages[0].Content); grown > 130 {
			t.Errorf("window %d: the note adds %d bytes", window, grown)
		}
		if strings.Contains(without.Messages[0].Content, "how this project looks") || with.PrefixHash == without.PrefixHash {
			t.Errorf("window %d: the note is not what tells the two prompts apart", window)
		}
	}
}

func TestShippedSkillsFitASmallModelTogether(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	all, problems := skills.Load(t.TempDir(), true)
	if len(all) == 0 || len(problems) > 0 {
		t.Fatalf("skills = %v, problems %v", all, problems)
	}
	for _, skill := range all {
		if most := skillBodiesFloor / skills.MaxLoaded; len(skill.Body) > most {
			t.Errorf("skill %s has %d bytes, but two of them must fit in %d", skill.Name, len(skill.Body), skillBodiesFloor)
		}
	}
}

func TestMockupNote(t *testing.T) {
	in := TurnInput{
		Goal: "make it bigger", ToolProtocol: "native", ContextWindow: 32768, WorkspaceRoot: t.TempDir(),
		ToolSpecs: []tools.Spec{{Name: "read", Description: "read"}}, DesignFile: "DESIGN.md",
	}
	without := BuildTurn(in)
	const page = ".muxon/mockups/zorp/index.html"
	in.Mockup = page
	for _, tt := range []struct {
		skills []skills.Skill
		load   bool
	}{
		{nil, false},
		{[]skills.Skill{{Name: "zorp", Description: "d"}}, false},
		{[]skills.Skill{{Name: "mockup", Description: "d"}}, true},
	} {
		in.Skills = tt.skills
		system := BuildTurn(in).Messages[0].Content
		if strings.Count(system, page) != 1 || !strings.Contains(system, "call preview again") || strings.Contains(system, "load the skill mockup") != tt.load {
			t.Errorf("with the skills %v the prompt should name the mock-up, and the skill %t:\n%s", tt.skills, tt.load, system)
		}
	}
	if strings.Contains(without.Messages[0].Content, "mock-up") {
		t.Errorf("the prompt has the note without a mock-up:\n%s", without.Messages[0].Content)
	}
}
