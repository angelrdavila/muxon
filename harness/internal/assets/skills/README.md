# Built-in skills

Every folder here with a `SKILL.md` ships with muxon as a [skill](../../../../docs/harness-architecture/tools/skills.md):

```text
<name>/SKILL.md
```

Nothing else has to change. `go test ./internal/skills` checks that each of them loads, and `go test ./internal/contextengine` that two of them fit a small model together: at most 4 KiB each.

This file is not a skill.
