# shell

Run one command in the workspace and wait for it to exit: install packages, build, or debug. It is not how source files are saved, and it is not how tests are judged: the verifier runs its own subprocess ([verifier.md](../verifier.md)), and targeted test runs go through [test](./test.md).

| | |
|--|--|
| **Args** | argv, optional cwd, timeout_seconds |
| **Limit** | 2 minutes by default, at most 10. The model sees the exit code and the last 100 lines or 8 KiB of combined output. |
| **Permission** | `edit`: the user approves each command. `full`: runs without asking. Headless: only with `--yolo`. Never in `read-only` or in evals. |

The argv is exec'd directly, not through a shell. `sh -c "..."` and similar are denied unless `allow_shell_strings = true`. Provider keys and secret env vars are removed from the environment. Shell operators such as `&&` are rejected with a hint to run one program per call, and so are recursive deletes that reach outside the workspace. The blocklist is a backstop; there is no sandbox yet ([security-and-policy.md](../security-and-policy.md#sandboxing)). Secrets in the output are redacted before the model sees them. After untrusted web content enters the goal, from `web_search` or a command that names a web address on another machine, every call needs approval, in every tier ([taint gating](../security-and-policy.md#prompt-injection)).

**Approval.** The user sees the exact argv, with unusual characters escaped, and picks *Allow once*, *Allow this command for the session*, or *Don't run it*. The session choice covers the same argv in the same directory only. Any other answer declines the command and is passed to the model.

**Changed files.** The harness compares the workspace before and after the command. If files changed, the goal needs a verify pass like any edit, and changed test or config files are listed as protected edits. Ignored files and installed packages don't count. `/undo` does not cover files that a command changed.

## Comparison

| Harness | What it does | Closer to |
|---------|--------------|-----------|
| **muxon** | One argv, no shell strings, a timeout, an output cap, a scrubbed env, and a blocklist. The user approves each command unless the tier is `full`. Not used for verify. |  |
| **OpenCode** | Shell is a normal tool, with approvals, and a wider command surface. |  |
| **Aider** | Optional and usually user-triggered (`/run`). |  |
| **Ante** | The daemon confirms commands. A profile can remove shell. |  |
| **Pi** | Shell is a tool you enable. Confirmation depends on the extension. |  |
| **Goose** | Prompts before a command runs. Extensions can add more than one shell. | closest |
