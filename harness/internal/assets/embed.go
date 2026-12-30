package assets

import "embed"

// ModelsYAML is the embedded default models manifest.
//
//go:embed models.yaml
var ModelsYAML []byte

// PromptFS holds versioned prompt templates.
//
//go:embed prompts/compact/*.tmpl prompts/standard/*.tmpl
var PromptFS embed.FS

// SkillsFS holds the skills that ship with muxon, as skills/<name>/SKILL.md.
//
//go:embed skills
var SkillsFS embed.FS
