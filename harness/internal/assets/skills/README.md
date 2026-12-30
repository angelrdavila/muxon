# Built-in skills

Every folder here with a `SKILL.md` ships with muxon as a [skill](../../../../docs/harness-architecture/tools/skills.md):

```text
<name>/SKILL.md
```

Nothing else has to change. `go test ./internal/skills` checks that each of them loads.

This file is not a skill. It also keeps the folder in the build when there are none.
