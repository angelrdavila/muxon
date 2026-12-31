---
"muxon": minor
---

You can start every new session in a git worktree of its own. Turn it on in the new General page of the settings in the desktop app, or write `always = true` under `[worktree]` in `~/.muxon/config.toml`. It counts for the desktop app and for `muxon` in the terminal, where `--worktree=false` works in the folder itself.
