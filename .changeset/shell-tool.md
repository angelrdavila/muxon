---
"muxon": minor
---

muxon can now run commands, such as `npm install` or a build, so it can install what a new app needs and read the errors itself.

- In the interactive UI, muxon shows each command and asks before running it. You can allow the same command for the rest of the session. With `permission = "full"` in `~/.muxon/config.toml`, it runs commands without asking, except after a web search or a command that fetched a web page.
- `muxon run` lets the model run commands only with `--yolo`.
- Files that a command changes are checked before the task counts as done.
- A project's `muxon.toml` can now only lower the permission tier, never raise it.
