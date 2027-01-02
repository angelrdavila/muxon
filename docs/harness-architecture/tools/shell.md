# shell

Run one command in the workspace and wait for it to exit: install packages, build, or debug. It is not how source files are saved, and it is not how tests are judged: the verifier runs its own subprocess ([verifier.md](../verifier.md)), and targeted test runs go through [test](./test.md).

| | |
|--|--|
| **Args** | argv, optional cwd, timeout_seconds, and secrets if the user has some |
| **Limit** | 2 minutes by default, at most 10. The model sees the exit code and the last 100 lines or 8 KiB of combined output. |
| **Permission** | `edit`: the user approves each command. `full` (auto mode): runs without asking. Headless: only with `--yolo`. Never in `read-only` or in evals. |

The argv is exec'd directly, not through a shell. `sh -c "..."` and similar are denied unless `allow_shell_strings = true`. Provider keys and secret env vars are removed from the environment. Shell operators such as `&&` are rejected with a hint to run one program per call, and so are recursive deletes that reach outside the workspace. The blocklist is a backstop; there is no sandbox yet ([security-and-policy.md](../security-and-policy.md#sandboxing)). Secrets in the output are redacted before the model sees them. After untrusted web content enters the goal, from `web_search` or a command that names a web address on another machine, every call needs approval, in every tier ([taint gating](../security-and-policy.md#prompt-injection)).

**Any installed program.** When `shell` is offered, the system rules say that it runs any command-line program, also for work outside the workspace, such as opening a pull request. They ask the model to check for a program instead of assuming that it is missing, to do such work only when the user asks for it, and to offer it when the user only asks about it. This is guidance. The approval below applies either way.

**Approval.** The user sees the exact argv, with unusual characters escaped, and picks *Allow once*, *Allow this command for the session*, *Don't run it*, or *Run commands and open sites without asking*. The session choice covers the same argv in the same directory only. Any other answer declines the command and is passed to the model.

**Auto mode.** *Run commands and open sites without asking*, `/auto` or Shift+Tab switches the session to the `full` tier, also for [sites](../security-and-policy.md#site-approval). It works while a goal runs, and also approves the command or site that waits for an answer at that moment. Trust, the refused commands and taint gating still apply. When web content makes a goal ask in auto mode, muxon says that auto mode is paused until the goal ends. It is not offered when `max_permission` is below `full`, and it ends with the session; `permission = "full"` in `~/.muxon/config.toml` starts every session in it.

**Secrets.** `secrets` names [secrets of the user](../secret-store.md) that the program gets as environment variables. Each use needs the user's approval, also in auto mode, and a headless run has none.

**Changed files.** The harness compares the workspace before and after the command. If files changed, the goal needs a verify pass like any edit, and changed test or config files are listed as protected edits. Ignored files and installed packages don't count. `/undo` puts back what a command changed, with the limits in [checkpoint](./checkpoint.md#storage).

**Beside other sessions.** A command has a lower priority than the user's programs. One with `timeout_seconds` above 120 may have to wait for the long commands of other sessions, which does not count toward its limit ([sharing the computer](../tool-runtime.md#sharing-the-computer)).

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | One argv, no shell strings, a timeout, an output cap, a scrubbed env, and a blocklist. The user approves each command unless auto mode (the `full` tier) is on. Not used for verify. |  |
| **OpenCode** | Shell is a normal tool, with approvals, and a wider command surface. |  |
| **Aider** | Optional and usually user-triggered (`/run`). |  |
| **Ante** | The daemon confirms commands. A profile can remove shell. |  |
| **Pi** | Shell is a tool you enable. Confirmation depends on the extension. |  |
| **Goose** | Prompts before a command runs. Extensions can add more than one shell. | closest |
