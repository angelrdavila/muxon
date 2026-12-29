---
"muxon": minor
---

Auto mode: muxon can run commands without asking about each one.

- Press Shift+Tab, type `/auto`, or pick "Run all commands without asking" when muxon asks about a command. It also works while a task runs, and the footer shows `auto`.
- muxon still asks after a web search or a command that fetched a web page. Commands run as you, without a sandbox.
- It lasts for the session. To start every session in auto mode, set `permission = "full"` under `[security]` in `~/.muxon/config.toml`. `max_permission` below `full` turns it off.
