# muxon gc

A session leaves two things in the workspace:

- `.muxon/sessions/<id>/`, with its trace and other files. A session appends to these files for as long as it runs.
- Shadow refs under `refs/muxon/sessions/<id>/`, when the workspace is a git repository. `base` is the state at session start. Each checkpoint adds `cp-<n>`. They are the only way to undo a session.

`session.GC(workspace, now)` prunes sessions that have been idle for 14 days or more and returns how many directories and refs it removed in total.

- **Idle time** counts from the last change to anything in the session's directory, at any depth. A session that started a month ago and wrote to its trace yesterday is still in use. The session id doesn't matter here.
- A session's directory and its refs go together. Refs of a session that stays are never touched.
- **Refs without a directory** are either from a session that is just starting or left over from one that was removed. The session id starts with its start time in UTC (`20060102T150405Z-xxxxxx`), so the age comes from there. If the id has no valid time, the refs stay.
- Refs outside `refs/muxon/sessions/` are never touched.
- Running it twice in a row removes nothing the second time.
