package skills

import (
	"fmt"
	"strings"
	"testing"
)

func loadedNames(set *Set) string { return names(set.Loaded()) }

func TestSetLoadsAtMostTwo(t *testing.T) {
	set := NewSet([]Skill{{Name: "one", Body: "1"}, {Name: "Two"}, {Name: "three"}}, nil)
	for _, name := range []string{"one", " two ", "ONE"} {
		if _, err := set.Load(name); err != nil {
			t.Errorf("Load(%q) = %v", name, err)
		}
	}
	if _, err := set.Load("three"); err == nil || !strings.Contains(err.Error(), "can load 2, and has loaded Two, one") {
		t.Errorf("Load() of a third skill = %v", err)
	}
	if got := loadedNames(set); got != "Two, one" {
		t.Errorf("loaded = %q", got)
	}
}

func TestSetNamesTheRealSkills(t *testing.T) {
	set := NewSet([]Skill{{Name: "release"}, {Name: "éclair"}}, nil)
	if _, err := set.Load("relaese"); err == nil || err.Error() != `unknown skill "relaese"; the skills are: release, éclair` {
		t.Errorf("Load() of an unknown skill = %v", err)
	}
	if _, err := NewSet(nil, nil).Load("x"); err == nil || !strings.Contains(err.Error(), "there are no skills") {
		t.Errorf("Load() without skills = %v", err)
	}
	var many []Skill
	for i := range 50 {
		many = append(many, Skill{Name: fmt.Sprintf("s%02d", i)})
	}
	if _, err := NewSet(many, nil).Load("x"); err == nil || !strings.HasSuffix(err.Error(), "s39, and 10 more") {
		t.Errorf("Load() of one of many = %v", err)
	}
}

func TestSetKeepsToItsRoom(t *testing.T) {
	room := 10
	set := NewSet([]Skill{{Name: "big", Body: strings.Repeat("a", 11)}, {Name: "six", Body: "123456"}, {Name: "five", Body: "12345"}}, func() int { return room })
	if _, err := set.Load("big"); err == nil || !strings.Contains(err.Error(), "11 bytes") || !strings.Contains(err.Error(), "leaves 10") {
		t.Errorf("Load() of a skill that does not fit = %v", err)
	}
	if _, err := set.Load("six"); err != nil {
		t.Fatal(err)
	}
	if _, err := set.Load("five"); err == nil || !strings.Contains(err.Error(), "leaves 4") {
		t.Errorf("Load() next to a loaded skill = %v", err)
	}
	room = 11
	if _, err := set.Load("five"); err != nil {
		t.Errorf("Load() with more room = %v", err)
	}
	if got := loadedNames(set); got != "five, six" {
		t.Errorf("loaded = %q", got)
	}
}

func TestCheck(t *testing.T) {
	workspace, project, _ := places(t)
	put(t, project, "a", skill("a", "x"))
	put(t, project, "b", skill("b", "x"))
	put(t, project, "c", skill("c", "x"))
	put(t, project, "broken", "x")
	for _, tt := range []struct {
		wanted  []string
		trusted bool
		want    []string
	}{
		{nil, false, nil},
		{[]string{"a", "b"}, true, nil},
		{[]string{"a"}, false, []string{`unknown skill "a"`}},
		{[]string{"a", "b", "c"}, true, []string{"can load 2"}},
		{[]string{"broken"}, true, []string{`unknown skill "broken"`, "broken/SKILL.md: it does not start with front matter"}},
	} {
		err := Check(workspace, tt.trusted, tt.wanted)
		if (err == nil) != (tt.want == nil) {
			t.Errorf("Check(%v) = %v, want %v", tt.wanted, err, tt.want)
			continue
		}
		for _, want := range tt.want {
			if !strings.Contains(err.Error(), want) {
				t.Errorf("Check(%v) = %v, want %q", tt.wanted, err, want)
			}
		}
	}
}
