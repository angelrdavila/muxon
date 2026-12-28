---
"muxon": patch
---

Fix four bugs that broke edits, tool calls and undo:

- An edit that matched except for its indentation no longer strips the indentation from the whole file.
- Diffs with more than one hunk now apply, and a hunk with a wrong line number moves to the one place where it fits.
- Tool calls that contain source code are recovered without changing the code.
- `muxon gc` keeps the undo history of sessions that are still in use. It only removes sessions idle for 14 days.
