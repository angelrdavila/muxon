# Security & policy

Security wraps **tool runtime**, **subprocess** execution, and **repo-supplied config**. Trust positioning: **ZDR** for inference metadata, **local control** for code execution.

## Zero data retention (product)

| Layer | Policy |
|-------|--------|
| **muxon-server** | Optional, and run by the company in its own network. No prompt/completion persistence; usage, audit, and test records stay with the company ([details](../api/approach.md#what-is-stored-and-where)). **BYOK direct mode unchanged.** |
| **Credentials** | **BYOK** — keys are never sent to us. With muxon-server, the company's server holds the model key. Never passed to subprocesses. |
| **Recommended defaults** | OSS models on DeepInfra when user configures `DEEPINFRA_API_KEY`; strict mode blocks unwanted third-party model routes |
| **Local traces** | User-owned disk; optional body-free mode |

## Workspace trust

Cloning a hostile repo and running `muxon` must not be equivalent to running its scripts. Repo-supplied surfaces that can execute or steer:

| Surface | Risk | Untrusted behavior |
|---------|------|--------------------|
| `.muxon/hooks/` | Runs as the user | Not run |
| Verify command (`muxon.toml`, `package.json`, `Makefile`) | Runs as the user | Interactive: shown and approved once. Headless: setup error unless `--trust` or `--verify-cmd` |
| `test` tool | Runs repo code | Disabled |
| Project `muxon.toml` `[security]` | Could loosen policy | Can only **tighten** (lower tier, add blocks) |
| Project `muxon.toml` `[providers]` | Could redirect inference and leak code | Ignored |
| Project `muxon.toml` `[design]` | Could name a file outside of the project | Ignored. Never leads out of the workspace, trusted or not |
| `.muxon/skills/`, `.muxon/memory/` | Prompt injection | Not loaded |
| `AGENTS.md` and source files | Prompt injection | Loaded, wrapped as untrusted content |

Trust is per workspace root and stored in `~/.muxon/trust.json` with a hash of the trust-relevant files (`muxon.toml`, `.muxon/hooks/*`, resolved verify command). When that hash changes, interactive mode asks again and shows what changed.

- **Interactive first run:** one prompt listing hooks, the verify command, and any policy the project config sets. Choices: trust, trust once, don't trust.
- **Headless / CI:** `--trust`, `MUXON_TRUST=1`, or a path prefix in the user's `trusted_roots`. CI checkouts of your own repo normally pass `--trust`.
- `muxon trust list | add | rm` manages the store.

A git worktree that muxon makes for a session is trusted with its project if both have the same `muxon.toml` and check command, and the worktree has no other instructions or skills than the project. Otherwise muxon asks, and names what differs. A worktree is made only of a trusted project, because git runs programs that the settings of a repository name.

### Chats without a project

A chat [without a project](./cli.md#without-a-project) works in a folder that muxon made, empty, below `~/.muxon/chats`. There is no trust question. The folder is not trusted in the sense of the table above, because later its files come from the model: its `muxon.toml`, hooks, skills, design file and `AGENTS.md` never count, not even in a later session, and nothing is written to `trust.json`.

This holds only for a folder that the database lists as made by muxon, at exactly that path, and that is a real directory and not a link. It is checked at the start and before each goal. Otherwise the session does not start. Such a folder, or one inside it, can't be opened as a project either. Permissions, approvals, the deny list and the protection of muxon's own files are the same as in a project.

Only such a folder is ever deleted, and no link in it is followed.

### Incognito chats

An [incognito chat](./cli.md#incognito) is a chat without a project, with the same rules, whose folder is not below `~/.muxon` but in the system's folder for temporary files:

| Path | Content |
|------|---------|
| `<temp>/muxon-incognito-<session>/files` | The workspace, with the trace, the snapshots for undo and pasted pictures in `.muxon` |
| `<temp>/muxon-incognito-<session>/muxon` | What would be in `~/.muxon` otherwise: a database of its own, copies of mock-ups, the browser profile |
| `<temp>/muxon-incognito-<session>/owner.json` | The path and a random token, which prove that muxon made the folder |
| `~/.muxon/incognito/<session>` | The same path and token, while the folder exists |

**One place decides.** `incognito.Home(folder)` and `db.OpenFor(folder)` lead everything about a folder to the right place, by the path alone. After the chat is closed they return an error, so that something that comes late is not written to `~/.muxon` instead. New code that keeps something about a session must use them. A test (`TestIncognitoWriters`) fails for a new use of `config.MuxonHome()` or `db.Open()` that is not explained there, and another one searches every file in the home folder for words of a chat.

**Shared files** that are about the whole program have nothing of the chat: its claim has no title, and the log of the desktop app has only the fixed messages without details while an incognito chat is open. Crash reports are off for that time.

**What the user saves stays.** Keys, sign-ins, settings and the [user's secrets](./secret-store.md) are not part of a chat, also if they are saved while one is open. A chat only reads `~/.muxon/secrets.json`. That it used a secret, and what the user allowed for it, is only in the memory of muxon and in the folder of the chat.

**Clean-up.** The program keeps the record in `~/.muxon/incognito` locked while it runs. Each start of muxon deletes the folders of records that nobody has locked. It deletes a folder only if it has the right name, is a real directory and has the same token. It follows no links. Anything else stays, and only the record goes.

## Config precedence

Lowest to highest:

1. Built-in defaults
2. User `~/.muxon/config.toml`
3. Project `muxon.toml` (only its tightening keys when untrusted)
4. Environment `MUXON_*`
5. CLI flags

Security keys are the exception: the user's `max_permission`, `deny` patterns, and `zdr_strict` are ceilings that later layers cannot loosen. `--yolo` raises the tier to the user's `max_permission` and auto-approves within it; it never exceeds it.

## Permission tiers

| Tier | Capabilities |
|------|----------------|
| `read-only` | search, list, read, repo-map, lsp, git read, memory read/search, ask_user, read-only subagent |
| `edit` | + patch, write, delete, git write, checkpoint, project memory write, test, writing subagent |
| `full` | + shell and process without asking, fetch and browser without asking, networked MCP |

Full list and per-tool notes: [tool-runtime.md](./tool-runtime.md#permissions).

In the `edit` tier, an interactive session asks before each `shell` command and `process` start. The user can allow the same command for the rest of the session, or turn on auto mode, which is the `full` tier for this session ([shell](./tools/shell.md)). Only the user can turn it on, never the model or the project.

A command or a website that gets one of the [user's secrets](./secret-store.md#who-decides) always needs the user's own approval, also in the `full` tier and in auto mode.

The approval of a `process` start also covers the restart after each check of the work, with the same command and folder. The process can run after the goal, until the user stops it or the session ends. The agent can't see or use the user's own terminals in the desktop app.

## Site approval

`fetch` and `browser` reach sites that the model chooses. A **site** is scheme, host and port together, so `http://localhost:3000` and `http://localhost:8080` are two. The user approves sites, not single pages:

| Tier | A site that is not approved yet |
|------|---------------------------------|
| `read-only` | The tools are not offered |
| `edit`, interactive | Asks: *Allow once*, *Allow this site for the session*, *Don't open it*, *Run commands and open sites without asking* (auto mode) |
| `full`, or auto mode | Opens it, but asks when the session is tainted |
| Headless | `full` with `--yolo` only. Denied when the session is tainted |

- The question shows the whole address and the site, with unusual characters escaped, and says when web content may have steered the model. Auto mode is not offered then.
- A site name with letters outside a–z is shown the way it is sent to the network (`xn--…`), with a warning that it may look like another one. An IP address has to be written in its usual form.
- A site that the user allowed for the session stays allowed when the session is tainted. One that only auto mode opened does not.
- Only the site is remembered. The trace and the log get only the site too, also of an address in an error, because the rest of an address can hold a secret, such as the one of a [preview](./tools/preview.md#the-page).
- The site of a [preview](./tools/preview.md#the-page) needs no approval once muxon has shown a page there, also in a tainted session. It is muxon's own server, on this computer, and has only files that the model can read anyway. The addresses of other sessions, and of [documents](./documents.md) that the user opens outside a session, are not in the conversation, and nobody can guess them. A page there that leads to another site needs that site's approval.
- *Allow once* covers that one call. For the browser it lasts until the page leaves the site.
- A redirect or a click that leads to another site needs that site's approval before it loads. For `fetch` a redirect is judged by what the session knew before the call, because the model has not read anything of the page yet.
- The browser starts without the user's sign-ins, so one approval covers reading, clicking and typing on a site.
- Only `http` and `https`, and no user name or password in the address. Link-local addresses (`169.254.0.0/16`, `fe80::/10`) are always refused, also when a name resolves to one, because cloud machines hand out keys there. Behind a proxy muxon looks the name up itself first; a name that only the proxy knows is left to the proxy.
- Never in evals.

This is a limit on where the model goes, not a wall against leaks: an approved site gets what the model sends to it, and a page can load things from other sites.

## Prompt injection

Untrusted content enters context through `read`, `search`, `fetch`, `browser`, MCP, subprocess output, and memory. Small workers are easier to steer, so the harness does not rely on the model resisting.

**Wrapping and fixed policy:**

- Every tool result is wrapped with source and trust level; the system prompt has one fixed rule that tool content is data ([context-engine.md](./context-engine.md#untrusted-content)).
- Policy never comes from content: tier, verify command, approvals, and provider routing cannot be changed by anything the model reads.

**Taint gating:**

Once `web_search`, `fetch`, `browser`, networked `mcp`, or a command that names a web address has brought in outside content, the session is **tainted** until the next user message. Pages from this computer (loopback addresses) do not taint. A [process](./tools/process.md) that was started with a web address taints each goal that sees its output. While tainted:

| Action | Interactive | Headless |
|--------|-------------|----------|
| `shell`, `process` start, networked `mcp` | Approval required | Denied |
| `fetch` or `browser` to a site that is not approved | Approval required | Denied |
| `git commit`, user-global memory write | Approval required | Denied |
| `read`, `patch`, `write`, `test` | Normal | Normal |

The user's next message clears the taint because the user has seen the content in the transcript.

Auto mode does not lift this. While it is on and the session is tainted, the CLI and the desktop app show it as paused. Turning it on never approves a request that was made after web content came in.

**Text in pictures.** A [screenshot](./tools/browser.md#screenshots) can show text that tries to steer the model, also text that the outline does not have.

- What covers it: the taint and the approvals above, which do not depend on what the model reads. The description of the tool says that text in a picture is part of the page. Where a protocol can't put a picture into a tool result, the message with the picture says that it is not from the user.
- What does not: a picture can't be wrapped as untrusted the way text is, nothing in it is escaped or scanned for secrets, and a page from this computer does not taint, even if it shows what others wrote. A model that sees pictures can be steered by them as by any text. That is also true for a picture that the user gives to a goal, which does not taint either.

## Shell guardrails

- **argv only;** `sh -c` style strings denied unless `allow_shell_strings = true`.
- Blocklist: `rm -rf /`, `curl | sh`, fork bombs, writing outside workspace root. The blocklist is a backstop, not a boundary; the sandbox is the boundary.
- Allowlist optional in `muxon.toml` for CI.
- Provider keys and secret env vars scrubbed from every subprocess.
- Secret redaction in trace: the values of the [user's secrets](./secret-store.md#hiding-the-values), patterns for API keys, `.env` paths.

## Sandboxing

| Layer | Scope |
|-------|-------|
| **Always on** | argv-only exec, env scrubbing, process-group kill, workspace path checks |
| **OS sandbox** | For `shell`, `process`, `test`, and the verifier: write access to the workspace and temp only, network off unless `[sandbox] network = true`. On by default for the `full` tier where a backend exists; opt-in for `edit`. |
| **Egress allowlist** | Per-command network allowlist when sandbox network is on (DvalinCode-style) |

Backends: macOS `sandbox-exec` profile; Linux bubblewrap, falling back to Landlock; **Windows has no native backend**, so `full` tier there prints a warning on every session and recommends WSL or a container. Any platform can use `[sandbox] backend = "docker"` to run subprocesses in a container with the workspace mounted, which is also the recommended CI setup.

## Ignore rules and secret paths

Prevention, not just redaction:

- `search`, `list`, and `repo-map` respect `.gitignore` (also in subdirectories) and `.muxonignore` (gitignore syntax). They always skip `.git`, and by default dependencies (`node_modules`, `vendor`, `.venv`).
- `dist`, `build` and `target` can hold source code, so they are skipped by name only in a project without a root `.gitignore`. Otherwise the project's own rules decide.
- `.muxonignore` has the last word: `!vendor/` shows a directory again.
- These rules don't hide [mock-ups](./tools/preview.md#mock-ups) in `.muxon/mockups/`, which are ignored only to keep them out of commits. The deny list below counts there too, and the rest of `.muxon/` is as before.
- **Secret deny list** — contents never returned by `read`/`search`, writes need approval:

```text
.env .env.* (except .env.example, .env.sample, .env.template)
*.pem *.key *.p12 *.pfx id_rsa* id_ed25519* *.keystore
.aws/** .ssh/** .gnupg/** .netrc .npmrc .pypirc
**/credentials* **/secrets.* *.tfstate
```

Users extend it with `[security] deny_read = [...]`. A denied read returns "path is on the secret deny list", so the model stops asking rather than guessing.

## Memory poisoning

Memory is injected into future sessions, so a poisoned note outlives the session that wrote it.

- Every note stores provenance: session id, the tool results it followed, timestamp, and whether the session was tainted.
- Project memory (`.muxon/memory/`) is written at `edit`; it is loaded only in trusted workspaces.
- User-global memory (`~/.muxon/memory/`) writes always need approval (headless: denied), because they affect every repo.
- Notes written while tainted are stored as `pending` and not injected until the user accepts them (`muxon memory review`).
- `muxon memory list | show | rm` for inspection.

## Network egress

DvalinCode-style:

- Per-request egress check for subprocesses.
- Enforced by the sandbox layer above.

## Audit trail (team policy)

This is the local log on one machine. The company-wide audit log is part of [muxon-server](../api/README.md).

- Hash-chained log of tool calls and approvals for compliance export.
- Off for solo use; on when a team policy requires it.

## Config surface: `muxon.toml`

```toml
[providers]                          # honored only in ~/.muxon/config.toml
catalog = "~/.muxon/catalog.json"     # BYOK provider registry (optional)
models_manifest = "models.yaml"      # or path to user override

[security]
permission = "edit"
zdr_strict = true
allow_shell = false
allow_shell_strings = false
deny_read = ["config/master.key"]

[security.shell]
block_patterns = ["rm -rf", "curl.*\\|.*sh"]

[security.env]
pass = ["PATH", "HOME", "GOPATH"]

[sandbox]
enabled = "auto"     # auto (on for full tier) | true | false
backend = "auto"     # auto | sandbox-exec | bubblewrap | landlock | docker
network = false

[design]
file = "docs/look.md"   # relative to the workspace, default DESIGN.md

[worktree]
setup = "make deps"     # prepares a new worktree before its first goal
timeout = "10m"         # default 10m
```

User-level `~/.muxon/config.toml` adds `max_permission`, `trusted_roots`, [`[browser]`](./tools/browser.md#which-browser), [`[llamacpp]`](./providers.md#model-files-with-llamacpp), [`[dictation]`](./providers.md#dictation) and `always` under `[worktree]`, which starts every new session [in a worktree](./cli.md#two-sessions-in-one-folder). A project can't set these.

### Worktree setup

A [worktree](./desktop-plan.md#step-42--worktrees-start) has the files of the project without those that git ignores, such as installed dependencies. `[worktree] setup` is a command that makes them. It runs in the folder of the session, without a shell, and only when the workspace is trusted. It gets no API keys. `MUXON_PROJECT` has the folder of the original project, so a script can also copy files from there. A command that fails does not stop the goal.

## Related

- [tool-runtime.md](./tool-runtime.md)  
- [providers.md](./providers.md) — ZDR model gating  
- [observability.md](./observability.md) — redaction in traces  
- [verifier.md](./verifier.md) — verify command trust
