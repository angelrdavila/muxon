package impl

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/angelrdavila/muxon/harness/internal/tools"
	"github.com/angelrdavila/muxon/harness/internal/tools/schema"
)

type skillTool struct{}

// NewSkill returns the tool that loads a skill by name.
func NewSkill() tools.Tool { return &skillTool{} }

func (skillTool) Name() string { return "skill" }

func (skillTool) Spec() tools.Spec {
	return tools.Spec{
		Name:        "skill",
		Description: "Load the instructions of one of the listed skills, before you start the task that it is for",
		Parameters:  schema.FromStruct(skillArgs{}),
	}
}

type skillArgs struct {
	Name string `json:"name" jsonschema:"required"`
}

func (skillTool) Run(_ context.Context, env *tools.Env, args json.RawMessage) (tools.Result, error) {
	var a skillArgs
	if err := json.Unmarshal(args, &a); err != nil {
		return tools.Fail(env, "skill", "invalid skill args"), nil
	}
	if env.Skills == nil {
		return tools.Fail(env, "skill", "there are no skills"), nil
	}
	skill, err := env.Skills.Load(a.Name)
	if err != nil {
		return tools.Fail(env, "skill", err.Error()), nil
	}
	return tools.OK(env, "skill", fmt.Sprintf("Loaded %s. Follow its instructions, which are now before the conversation. They stay until this goal ends.", skill.Name), 0, 0), nil
}
