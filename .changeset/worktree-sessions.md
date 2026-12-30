---
"muxon": minor
---

Several sessions can work on one project at the same time. A new session can get a git worktree: a copy of the project on a branch of its own, so the sessions don't touch each other's files. In the desktop app, choose "New session in a worktree…" in the menu of a project, or accept the offer when another session already works there. In the CLI, start `muxon --worktree`. You choose whether your uncommitted changes come along. The chat shows the branch and the folder, and muxon keeps both when you archive or delete the session. With `[worktree] setup` in `muxon.toml`, a command prepares each new worktree, for example by installing dependencies.
