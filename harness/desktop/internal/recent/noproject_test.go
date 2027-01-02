package recent

import (
	"slices"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/app"
)

func TestChatsWithoutAProject(t *testing.T) {
	t.Setenv("MUXON_HOME", t.TempDir())
	chats, err := app.NoProjectFolder()
	if err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	is := func(after string, collapsed ...string) {
		t.Helper()
		projects, err := Projects()
		if err != nil || slices.Contains(projects, chats) {
			t.Errorf("after %s, the projects are %q, %v", after, projects, err)
		}
		if got, err := Collapsed(); err != nil || !slices.Equal(got, collapsed) {
			t.Errorf("after %s, collapsed are %q, %v, want %q", after, got, err, collapsed)
		}
	}
	for _, step := range []struct {
		name string
		do   func() error
		want []string
	}{
		{"collapse", func() error { return SetCollapsed(chats, true) }, []string{chats}},
		{"a project", func() error { return Add(project) }, []string{chats}},
		{"open a chat", func() error { return Add(chats) }, nil},
		{"collapse all", func() error { return SetCollapsedAll(true) }, []string{project, chats}},
		{"expand all", func() error { return SetCollapsedAll(false) }, nil},
	} {
		if err := step.do(); err != nil {
			t.Fatal(err)
		}
		is(step.name, step.want...)
	}
}
