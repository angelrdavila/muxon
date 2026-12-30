# process

Start a process that outlives one tool call, then read its output later. This is for dev servers and watchers. Tests that should finish stay on [shell](./shell.md).

| | |
|--|--|
| **Args** | action (`start`, `read`, `stop`), argv, optional name, cwd, wait_seconds |
| **Limit** | 4 running processes. A read returns the last 100 lines or 8 KiB. |
| **Permission** | Same as [shell](./shell.md): in the `edit` tier the user approves each start. |

`start` returns once the first output has gone quiet, the process has exited, or 10 seconds have passed, so a crash at startup shows up in the result.

Processes are killed when the goal ends, when muxon exits, and before the harness verifies the work, because a dev server can hold the port or build directory that the check needs. If muxon itself is killed, a process can stay behind. Output is redacted the same way as shell output. The same argv-only, env-scrubbing, and sandbox rules as `shell` apply ([tool-runtime.md](../tool-runtime.md#subprocesses)).

**Changed files.** What a process changes while it starts is noted, verified and undone like the changes of a [shell](./shell.md) command. Changes that it makes later are noted at the next `read` or `stop` and verified, but not undone, because muxon can't tell them from its own edits in the meantime.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Named start, read, and stop. Log reads are capped. The goal stops leftovers. Tests stay on shell. |  |
| **OpenCode** | Long commands are usually a shell call. |  |
| **Aider** | `/run` is one-shot. |  |
| **Ante** | The daemon can hold a turn. Background processes are not the published model. |  |
| **Pi** | An extension can manage one. |  |
| **Goose** | Extensions run long jobs beside the session. | closest |
