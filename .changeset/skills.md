---
"muxon": minor
---

muxon has skills: procedures that the model loads when a task needs one. Put yours in `~/.muxon/skills/<name>/SKILL.md`, or in `.muxon/skills/<name>/SKILL.md` of a project that you trust, with a `description` in the front matter. The model sees the names and descriptions, and loads at most two per goal. muxon tells you when it can't use a file and why. `muxon run --no-skills` turns them off. Without skills nothing changes.
