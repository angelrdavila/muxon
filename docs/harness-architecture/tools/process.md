# process

Start a process that outlives one tool call, then read its output later. This is for dev servers and watchers. Commands that should finish stay on [shell](./shell.md).

| | |
|--|--|
| **Args** | action (`start`, `read`, `stop`, `list`), name, argv, optional cwd, optional wait_seconds |
| **Limit** | A read returns the last 16 KiB. At most 8 processes at once. `wait_seconds` is at most 60. |
| **Permission** | `start` needs the same approval as [shell](./shell.md) and follows its rules in every tier. The other actions need none. Never in evals. |

`start` waits a moment before it returns, so that a command that fails at once is reported with its exit code and output. `read` with `wait_seconds` returns when there is new output, when the process ends, or when the time is up. The harness does not guess when a server is ready or which port it uses: the model reads that in the output.

**Lifetime.** Processes belong to the session, not to the goal, so the user can say "now try the login" while the server still runs. They end, with everything they started, when the session closes, when the app or CLI quits, and at the end of `muxon run`. If muxon itself is killed they can stay behind.

**What the user sees.** Both interfaces show how many processes run, name them, and can stop one.

**Changed files.** A process can write files at any time. The harness compares the workspace when the process is started, read and stopped, and changes count as they do for `shell`. `/undo` does not cover them.

Output is redacted the same way as shell output. The same argv-only and env-scrubbing rules apply ([tool-runtime.md](../tool-runtime.md#subprocesses)). Reading twice is normal, so `read` and `list` are never answered from the result cache and do not count as a loop while the process runs.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Named start, read, and stop. Log reads are capped. The session stops leftovers. Tests stay on shell. |  |
| **OpenCode** | Long commands are usually a shell call. |  |
| **Aider** | `/run` is one-shot. |  |
| **Ante** | The daemon can hold a turn. Background processes are not the published model. |  |
| **Pi** | An extension can manage one. |  |
| **Goose** | Extensions run long jobs beside the session. | closest |
