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

// LogosFS holds the logos that a provider of the manifest can name, as logos/<name>.svg. They
// are from Lobe Icons (https://github.com/lobehub/lobe-icons, MIT; see logos/LICENSE). The
// trademarks belong to their owners.
//
//go:embed logos/*.svg logos/LICENSE
var LogosFS embed.FS
