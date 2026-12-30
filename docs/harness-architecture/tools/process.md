# process

Start a process that outlives one tool call, then read its output later. This is for dev servers and watchers. Commands that should finish stay on [shell](./shell.md).

| | |
|--|--|
| **Args** | action (`start`, `read`, `stop`, `list`), name, argv, optional cwd, optional wait_seconds |
| **Limit** | A read returns at most the last 16 KiB. At most 8 processes at once. `wait_seconds` is for `read` and at most 60. |
| **Permission** | `start` needs the same approval as [shell](./shell.md) and follows its rules in every tier. The other actions need none. Never in evals. |

`start` waits two seconds before it returns, so that a command that fails at once is reported with its exit code and output. `read` returns what is new since the last read. If nothing is new, it says so and shows the output so far. With `wait_seconds` it returns when there is new output, when the process ends, or when the time is up. The harness does not guess when a server is ready or which port it uses: the model reads that in the output.

**Names.** The model names a process when it starts it, with up to 40 characters. Two running processes can't have the same name. After a process has ended, its name is free again, and its output can still be read until another one takes the name or 8 newer ones have ended.

**Input.** A process gets an input that stays open and empty, because some servers quit when their input ends.

**Lifetime.** Processes belong to the session, not to the goal, so the user can say "now try the login" while the server still runs. Cancelling a goal does not stop them either. They end, with everything they started, when the user clears the chat, opens another session, or quits the app or the CLI, also by closing the terminal, and at the end of `muxon run`, also with Ctrl+C. How they are stopped is in [tool-runtime.md](../tool-runtime.md#subprocesses).

They can stay behind in three cases: muxon itself is killed, a program moves itself out of its process group, or, on Windows, a program ends by itself and leaves others running.

**What the user sees.** Both interfaces show how many processes run, name them, and can stop one: the CLI in its footer and with `/processes`, the desktop app in the line above the chat. The next `read` tells the model that the user stopped it.

**Changed files.** A process can write files at any time. The harness compares the workspace when a process is started, read, listed and stopped, and before the goal ends. If files changed, the goal needs a verify pass, as after `shell`. A process that writes all the time asks for one pass, not for one after every write. Changes between two goals don't count, because they can't be told apart from the user's own edits. `/undo` does not cover files that a process changed.

**Web content.** If the argv names a web address on another machine, reading the output [taints](../security-and-policy.md#prompt-injection) the goal, also in a later goal.

Output is redacted the same way as shell output, and escape codes and control characters are removed. The same argv-only and env-scrubbing rules apply ([tool-runtime.md](../tool-runtime.md#subprocesses)). Reading twice is normal, so `read` and `list` do not count as a [loop](../session-director.md#loop-detection) while a process runs. Starting the same failing command again and again does.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Named start, read, and stop. Log reads are capped. The session stops leftovers. Tests stay on shell. |  |
| **OpenCode** | Long commands are usually a shell call. |  |
| **Aider** | `/run` is one-shot. |  |
| **Ante** | The daemon can hold a turn. Background processes are not the published model. |  |
| **Pi** | An extension can manage one. |  |
| **Goose** | Extensions run long jobs beside the session. | closest |
