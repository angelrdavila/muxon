---
"muxon": minor
---

You can now chat without choosing a project. In the desktop app, click **+** beside "No project" at the top of the sidebar. In the CLI, run `muxon --no-project`, `muxon run --no-project -p "<goal>"` or `muxon resume --no-project`. Each chat works in an empty folder of its own in `~/.muxon/chats`, so muxon can still write scripts and documents there. `muxon resume --list` lists the saved sessions of a project, or with `--no-project` those chats.
