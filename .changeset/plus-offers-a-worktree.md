---
"muxon": patch
---

In the desktop app, **+** beside a project still opens a new session at once, and you can now choose below the prompt box where it works: in the project folder or in a new worktree. The worktree is made when you send the first goal. Before, a new worktree was only in the **…** menu of the project. It now always starts from the last commit, without a question. To take uncommitted changes along, use `muxon --worktree --uncommitted`. A menu in the list of sessions also stays open now when another session starts or ends.
