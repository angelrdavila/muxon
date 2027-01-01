package impl

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/angelrdavila/muxon/harness/internal/skills"
	"github.com/angelrdavila/muxon/harness/internal/tools"
)

func TestSkillTool(t *testing.T) {
	t.Parallel()
	zorp := skills.Skill{Name: "zorp", Description: "Zorp it", Body: "Zorp with both hands."}
	for _, tt := range []struct {
		name string
		all  []skills.Skill
		args string
		ok   bool
		want string
	}{
		{"loads", []skills.Skill{zorp}, `{"name":"Zorp"}`, true, "Loaded zorp."},
		{"unknown", []skills.Skill{zorp}, `{"name":"nope"}`, false, `unknown skill "nope"; the skills are: zorp`},
		{"no name", []skills.Skill{zorp}, `{}`, false, `the skills are: zorp`},
		{"wrong type", []skills.Skill{zorp}, `{"name":3}`, false, "invalid skill args"},
		{"no skills", nil, `{"name":"zorp"}`, false, "there are no skills"},
	} {
		t.Run(tt.name, func(t *testing.T) {
			env := &tools.Env{}
			if tt.all != nil {
				env.Skills = skills.NewSet(tt.all, nil)
			}
			res, err := NewSkill().Run(context.Background(), env, json.RawMessage(tt.args))
			if err != nil || res.OK != tt.ok || !strings.Contains(res.Text, tt.want) {
				t.Errorf("Run(%s) = %+v, %v, want ok %t with %q", tt.args, res, err, tt.ok, tt.want)
			}
			if strings.Contains(res.Text, zorp.Body) {
				t.Error("the body is in the result, which the model must not follow")
			}
			if tt.all != nil && len(env.Skills.Loaded()) > 0 != tt.ok {
				t.Errorf("loaded = %+v", env.Skills.Loaded())
			}
		})
	}
}
