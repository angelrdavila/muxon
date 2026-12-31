# skill

Load one procedure by name. The prompt holds a catalog with the name and one line of each skill. The body of a skill is in the prompt only after this tool ran, and at most two bodies per goal.

| | |
|--|--|
| **Args** | name |
| **Limit** | Two loaded skills per goal. Bodies count toward the context budget. |
| **Permission** | any tier |

A skill is instructions. It does not add a new executable tool, and it cannot change permissions or the verify command.

## Files

A skill is a folder with a `SKILL.md`, in the format that other agents use too:

```markdown
---
name: release
description: How to cut a release of this project
---

1. …
```

- `description` is required. It is what the model decides by. Without `name`, the name of the folder counts. Other fields are ignored.
- The model sees only `SKILL.md`. The body can name other files, and the model reads them with [read](./read.md) if they are in the workspace.
- `SKILL.md` can have up to 128 KiB. Folders that start with a dot are ignored.

| Source | Folder | Offered |
|--------|--------|---------|
| Built in | `internal/assets/skills/`, part of the binary | always |
| User | `~/.muxon/skills/` | always |
| Project | `.muxon/skills/` | only in a [trusted workspace](../security-and-policy.md#workspace-trust) |

If two have the same name, the lower one in this table wins. Upper and lower case do not matter. To share the skills of a project whose `.gitignore` has `.muxon/`, replace that line with `.muxon/*` and `!.muxon/skills/`.

A new folder `internal/assets/skills/<name>/` with a `SKILL.md` is a built-in skill, without any other change. The body has to fit a small model: at most 4 KiB, so that two fit together.

| Built-in skill | What it is for |
|----------------|----------------|
| `design-file` | Write or update the [design file](../context-engine.md#design-file) of the project. `/design` and the button of the desktop app start a goal with it. |
| `mockup` | Make or change a [mock-up](./preview.md#mock-ups) of a screen, before any real code changes. It may load `design-file` as the second skill of the goal. |

A skill that can't be used, for example because its front matter is broken, is left out. The user reads the file and the reason once per session, and `muxon run` writes them to stderr. The event is `skill.skipped` ([observability](../observability.md)).

## In the prompt

- **Catalog.** It is part of the stable prefix and takes at most 1% of the turn budget. If the skills don't fit, their descriptions get shorter. If the names alone don't fit, the last ones are left out and the prompt says how many. They can still be loaded by name.
- **Bodies.** They come right after the system message, outside of the cached prefix. They are not in the result of the tool, because the rules tell the model to follow no instructions from a tool result. All loaded bodies together may take 25% of the turn budget, or 8 KiB if that is more. A skill that doesn't fit is refused with its size and the room that is left.
- **Until the goal ends.** Compaction does not touch loaded bodies. The next goal starts without them, except when `/continue` takes up a goal that stopped early. After a restart of muxon, `/continue` starts without them too.
- **No skills.** With `--no-skills` and in evals the tool is not offered, and the prompt says `Skills: (none)`.

An interface can start a goal with a skill already loaded, through `Session.SendWith`. A name that does not exist is an error, and no goal starts.

A goal that paused, failed or was stopped hands its skills to the next one, whether the user continues with the button or command or types something. A skill that is gone by then is left out. After a goal that is done, the next one starts without them.

[Evals](../../../evals/README.md) and `muxon run --eval` never offer skills, so that results stay comparable. `muxon run --no-skills` does the same for one run.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | A catalog of names in the prompt. The body loads on demand, two at a time. Instructions only. |  |
| **OpenCode** | Skills are files the agent can load, often next to MCP. |  |
| **Aider** | No skill catalog. Conventions stay in one file. |  |
| **Ante** | A profile swaps prompt, tools, skills, and memory together. |  |
| **Pi** | Skills are a primary extension surface. | closest |
| **Goose** | A recipe can also turn tools on. |  |
