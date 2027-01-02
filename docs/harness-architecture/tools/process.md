# process

Start a process that outlives one tool call, then read its output later. This is for servers, watchers and the app that the user works on. Tests that should finish stay on [shell](./shell.md).

| | |
|--|--|
| **Args** | action (`start`, `read`, `stop`), argv, optional name, cwd, wait_seconds, and secrets if the user has some |
| **Limit** | 4 running processes. A read returns the last 100 lines or 8 KiB. |
| **Permission** | Same as [shell](./shell.md): in the `edit` tier the user approves each start. |

`start` returns once the first output has gone quiet, the process has exited, or 10 seconds have passed, so a crash at startup shows up in the result.

**How long it runs.** In a session with a user, a process goes on after the goal, so that the user can try the app. It ends when the model or the user stops it, or when the session ends. In the desktop app it also goes on while the user looks at another session. SIGTERM and a closed terminal end the session too. The next goal starts with a note of what still runs. In a headless run, all processes end with the goal.

**While the work is checked.** muxon stops the processes before it verifies, because a server can hold the port or build directory that the check needs, and starts them again after it with the same command. The approval of the first start covers this. A process that the user stops in the meantime stays stopped. A new goal starts with a note to the model about the processes of earlier goals that still run.

**How it stops.** On macOS and Linux the process group first gets SIGTERM, and SIGKILL two seconds later. Windows has no polite way for these programs, so they are ended at once. What a process leaves behind in its group when it ends is killed too, except on Windows. If muxon itself is killed, a process can stay behind.

**What the user sees.** Both interfaces show how many processes run, and can show the output and stop one: the CLI with `/processes` ([cli.md](../cli.md)), the desktop app in its Terminal tab. The model learns when the user stopped a process. The last 256 KiB of output are kept for each, and the last four that ended stay in the list.

**Waiting for it.** Reading a process again and again is not taken for a [loop](../session-director.md#loop-detection) while it runs. Reading one that has ended is.

**Web content.** A process whose argv names a web address on another computer taints each goal that sees its output, not only the one that started it ([prompt injection](../security-and-policy.md#prompt-injection)).

**Not a terminal.** The output goes through a pipe and nothing can be typed, so a program that needs a keyboard or a full screen does not work here. Some programs print less, or later, than in a terminal.

Output is redacted the same way as shell output, and `secrets` works as [there](./shell.md). The same argv-only, env-scrubbing, and sandbox rules as `shell` apply ([tool-runtime.md](../tool-runtime.md#subprocesses)).

**Changed files.** What a process changes while it starts is noted, verified and undone like the changes of a [shell](./shell.md) command. Changes that it makes later are noted at the next `read` or `stop` and verified, but not undone, because muxon can't tell them from its own edits in the meantime.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | Named start, read, and stop. Log reads are capped. The user sees and stops them too. The session stops leftovers. Tests stay on shell. |  |
| **OpenCode** | Long commands are usually a shell call. |  |
| **Aider** | `/run` is one-shot. |  |
| **Ante** | The daemon can hold a turn. Background processes are not the published model. |  |
| **Pi** | An extension can manage one. |  |
| **Goose** | Extensions run long jobs beside the session. | closest |
