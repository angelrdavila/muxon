---
"muxon": minor
---

Undo, resume, escalation and error recovery now work:

- **`/undo`** reverts the latest file changes, whichever tool made them: edits, new files, deletes, moves and commands. Repeat it to go further back. It changes nothing if you edited those files yourself in the meantime. The undone versions are kept in `.muxon`, in case you want one back. Files your `.gitignore` excludes can't be restored after a command changed them, and muxon names them.
- **`muxon resume`** continues the conversation. Before, it started an empty one. `/continue` also works after a crash.
- **Stronger model:** when the model is stuck, muxon switches once per goal to a stronger one from the same provider. For DeepInfra that is Qwen4-Max, for OpenCode Go Kimi, and for Anthropic Opus, and they cost more. Choose another with `"escalated"` in `catalog.json`, or turn it off with `max_escalations = 0` under `[session]` in `~/.muxon/config.toml`. `/escalate` says so when there is no stronger model.
- **Checks that hang** are stopped after 10 minutes. Set `[verify] timeout = "20m"` in `muxon.toml` for a slower one.
- **Provider errors:** a wrong key fails at once instead of being retried, and muxon waits as long as a busy provider asks. A conversation that is too long for the model is shortened and sent again. Replies that hit the output limit are retried with a higher one.
