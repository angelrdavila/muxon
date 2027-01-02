# Tool runtime

The tool runtime executes every tool in [tools/README.md](./tools/README.md). It checks permission, runs the call, truncates the result, and redacts secrets before the model sees the result.

## Rules

- A small schema per tool. The director chooses an active phase. How tools are offered depends on the model's `tool_protocol`, and whether output is constrained depends on `structured_output`. See [tools/README.md](./tools/README.md#tool-calling-protocols).
- Every reply goes through the same intake: separate reasoning, salvage in-text calls, validate against the schema, then execute or return one error ([salvage](./tools/README.md#salvage-before-repair)).
- A call identical to a recent one on unchanged files is answered from the result cache and counted for [loop detection](./session-director.md#loop-detection). Calls that read something that changes by itself, such as a running process or an open page, are always run.
- A call outside the active phase or tier is rejected with a one-line error, not executed.
- Reads are safe. File changes go through `patch`, `write`, `delete`, and `git`.
- `shell` is not how source is saved, and it is not how verification runs. The verifier runs its own subprocess ([verifier.md](./verifier.md)).
- Streamed reply text is not written to disk.
- Each model call sets `max_tokens`. Tool arguments count as output tokens. A `write` body also counts against the file size cap.

## Permissions

| Tier | Tools |
|------|--------|
| `read-only` | search, list, read, repo-map, lsp, git status/diff/log, todo, skill, preview, memory read/search, ask_user, subagent (read-only child), checkpoint list |
| `edit` | + patch, write, delete, export, git commit and worktree, memory write (project), checkpoint save/restore, test, subagent (writing child) |
| `full` | + shell, process, fetch and browser without asking, MCP servers that write or use the network |

- `finish` is allowed in every tier. It requires a verifier pass whenever the session changed the workspace, except for [mock-ups](./tools/preview.md#mock-ups).
- Writing user-global memory (`~/.muxon/memory/`) needs approval in every tier. See [memory](./tools/memory.md).
- `test` runs repo code, so like the verifier it also requires workspace trust.
- In the `edit` tier of an interactive session, `shell` and `process` are offered and the user approves each command. See [shell](./tools/shell.md).
- In the same sessions `fetch` and `browser` are offered and the user approves each site. See [site approval](./security-and-policy.md#site-approval).
- Hooks run as the user and can deny a call before it starts. They only run in trusted workspaces.

The user's `max_permission` in `~/.muxon/config.toml` caps every session. Project config and flags can lower the tier; they cannot raise it above that cap. See [security-and-policy.md](./security-and-policy.md#config-precedence).

## Files

- **Workspace root only.** Paths are resolved and symlinks followed before the check; anything outside the root is rejected.
- **Ignore rules.** `search`, `list`, and `repo-map` skip `.gitignore` and `.muxonignore` matches and dependency directories ([security-and-policy.md](./security-and-policy.md#ignore-rules-and-secret-paths)). `read` of an ignored-but-not-secret path is allowed when named explicitly.
- **Secret paths.** `read`, `search`, and `list` never return the contents of the secret deny list (`.env*` except `.env.example`, keys, credentials). Writes to those paths need approval. List in [security-and-policy.md](./security-and-policy.md#ignore-rules-and-secret-paths).
- **Stale reads.** The runtime records a file's content when the model reads or writes it, so a second edit needs no re-read. `patch` and `write` on a file whose current hash differs from the last one the model saw (the user edited it meanwhile) are rejected with "file changed since you read it; re-read lines X–Y." This turns silent patch failures into one clear repair step.
- **Atomic writes.** Every write goes to a temp file in the same directory and is renamed into place.

## Subprocesses

Applies to `shell`, `process`, `test`, hooks, and the verifier.

- **argv only.** Commands are exec'd directly, never through `sh -c`. A call whose argv is a shell (`sh`, `bash`, `zsh`, `cmd`, `powershell`) with `-c` is denied. This keeps the blocklist meaningful.
- **Env scrubbing.** Provider keys (every `api_key_env` in the manifest and catalog) and common secret variables (`*_API_KEY`, `*_TOKEN`, `*_SECRET`, `AWS_*`) are removed from the child environment. Allowlist with `[security.env] pass = [...]`. A `shell` or `process` call can name [secrets of the user](./secret-store.md), which only that command gets.
- **Process groups.** Each subprocess gets its own group so timeouts and interrupts kill the whole tree.
- **Priority and turns.** Commands give way to the user's own work, and only two long ones run at once. See [Sharing the computer](#sharing-the-computer).
- **Background.** Only `process` outlives its tool call, and in a session with a user also the goal. The session owns these processes and stops them when it ends ([process](./tools/process.md)).
- **The browser** of [`browser`](./tools/browser.md#which-browser) belongs to the session in the same way. Without a session, as in `muxon run`, the director makes one for the goal and ends it.
- **Sandbox** when enabled: see [security-and-policy.md](./security-and-policy.md#sandboxing).

### Sharing the computer

Several sessions can run test suites and builds at the same time, on the computer that the user works on. Two rules keep it usable. They know nothing about what a command is, so they hold for any tool and language.

**Lower priority.** What an agent runs, with everything that it starts, gets the CPU after muxon and the user's programs: below-normal priority on Windows, nice value 10 on macOS and Linux. When nothing else needs the CPU, it is as fast as before. If the system refuses, the command runs all the same.

| Lower | Normal |
|-------|--------|
| `shell`, `process`, `test`, the `git` tool with its hooks, the verifier, the setup command of a worktree | muxon and its window, its own git calls, `search`, the user's terminals and programs |
| | **The local model server.** The user waits for its answers, and at the same priority as the builds it would be slow just when they run. |
| | **The browser.** It works in short bursts while a tool waits for it with a short time limit, and would miss that limit behind a build. |

**Turns.** Priority does not relieve the disk, the memory or a virus scanner. So at most two long commands (`turns.Most`) run at once, in all muxon windows and terminals of the user together. The others wait.

- A command is long if it is *allowed* to run for more than two minutes (`turns.Long`): the verifier, `test` and the worktree setup with their default limits, and a `shell` call that asks for it with `timeout_seconds`. That is known before it runs, without a list of names. Shorter ones never wait, so a `git status` is not held up by a test suite.
- A background process takes no turn, because it may run for days.
- The time limit starts after the wait, and so do the clock of a check and the look at which files change. The user can stop a goal that waits.
- Both interfaces say in the chat that a command waits and why, and when it starts. `muxon run` writes it to stderr.
- A turn is a locked file in `~/.muxon/turns/`. The system frees it when muxon ends, however it ends. If files can't be locked, commands run without turns and the log says so.
- Every command of an agent has `MUXON_YIELDS=1` in its environment. A muxon that runs inside one, as in its own tests, takes no turns. Otherwise it could wait for a turn that the command around it has.
- Whoever looks first gets a free turn, so there is no fixed order.
- Evals take no turns, because the wait would count as time of the trial.

A command that is allowed less than two minutes can still be heavy, and two long ones can still fill the memory together.

## Results

- Every result is wrapped with its source and trust level before it enters context ([context-engine.md](./context-engine.md#untrusted-content)).
- Outputs are capped per tool and redacted with the trace redaction patterns.
- After outside content from `fetch`, `browser`, `web_search` or networked `mcp` enters the session, the runtime marks the session **tainted**; see [security-and-policy.md](./security-and-policy.md#prompt-injection) for what that gates.

## Related

- [tools/README.md](./tools/README.md)
- [security-and-policy.md](./security-and-policy.md)
- [verifier.md](./verifier.md)
- [context-engine.md](./context-engine.md)
