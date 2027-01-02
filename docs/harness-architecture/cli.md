# CLI surface

**Status:** Pre-implementation. Defines commands, flags, and interactive layout. The loop itself lives in [session-director.md](./session-director.md); this doc is how users and CI invoke it.

## Goals

| Goal | CLI implication |
|------|-----------------|
| **CLI-first** | One binary; default path is interactive in a repo. |
| **Same loop everywhere** | `muxon`, `muxon run`, and `muxon eval` all drive the same session director. |
| **Cost visible** | Status line and `muxon cost` show tokens and $ every session. |
| **CI-friendly** | `muxon run` has stable exit codes, `--json`, and no prompts when flags say so. |
| **ZDR** | No upload; traces stay under `.muxon/sessions/`, chat history in `~/.muxon/muxon.sqlite`. |

Non-goals for v1 CLI: plugin marketplace, multi-session dashboard. Several sessions at once belong in the [desktop app](./desktop-plan.md), which runs the same loop.

---

## Entry points

| Invocation | When | Behavior |
|------------|------|----------|
| **`muxon`** | User in a repo (default) | Start or resume **interactive** session (TUI). Equivalent to `muxon chat`. |
| **`muxon chat`** | Explicit REPL | Same as `muxon`; optional `[path]` to set workspace root. |
| **`muxon run -p "…"`** | Scripts, CI, eval | **Headless** one goal; stdout is progress + final summary; trace on disk. |
| **`muxon <subcommand>`** | Setup, ops, debug | No agent loop (see command tree below). |

Global flags (all subcommands that touch a workspace):

| Flag | Effect |
|------|--------|
| `-C`, `--directory` | Workspace root (default: cwd). |
| `--json` | Machine-readable events on stdout (headless and some subcommands). |
| `-q`, `--quiet` | Errors and final outcome only. |
| `-v`, `--verbose` | Extra harness logging (`slog` to stderr). |

Flags of `muxon` and `muxon chat`:

| Flag | Effect |
|------|--------|
| `--worktree` | Start in a new git worktree on a branch of its own ([below](#two-sessions-in-one-folder)). `--worktree=false` works in the folder itself, also with `[worktree] always`. |
| `--no-project` | Chat without a project, in a folder of its own ([below](#without-a-project)). Also on `muxon run` and `muxon resume`. |
| `--incognito` | Chat without a project and keep nothing of it ([below](#incognito)). |
| `--uncommitted` | With `--worktree` or `[worktree] always`: take the uncommitted changes along, without the files that git ignores. |

Environment mirrors flags where noted: `MUXON_TRUST`, `MUXON_*` per [security-and-policy.md](./security-and-policy.md#config-precedence).

---

## Command tree (v1)

```text
muxon                          # → chat (interactive)
muxon chat [path]

muxon run -p PROMPT [flags]    # headless goal
muxon resume [session-id]      # interactive; latest in cwd or its worktrees if id omitted
muxon resume --list            # the saved sessions instead; --json for scripts

muxon doctor                   # keys, providers, rg, optional LSP, tool-parser hints
muxon cost [--last]            # session totals from trace

muxon auth login <provider>    # sign in in the browser, or save a key in the keychain
muxon auth logout <provider>   # sign out and delete the saved key
muxon connect [address]        # log in to a company muxon-server; no address = refresh its models
muxon disconnect               # forget the server and its key
muxon models list|show|probe   # manifest + catalog + probe → suggested profile
muxon models list --all [text] # the models of all providers with their prices; --sort name|cost
muxon models add <source>      # a model for llama.cpp: a link, a file, a folder or the address of a server
muxon models local|remove      # what was added, and take it back

muxon trust list|add|rm        # ~/.muxon/trust.json
muxon worktrees                # git worktrees of the project: uncommitted work, size, last session
muxon worktrees delete --merged  # delete those whose work is in the main branch
muxon secrets                  # what the model can use without seeing it (secret-store.md)
muxon secrets add|replace|edit|remove
muxon docs [text]              # documents of the project; --all for every project, --json for scripts
muxon docs open|add|rename|move|remove|export|folder
muxon memory list|show|rm|review

muxon trace export|record|replay
muxon eval run|basket|report|compare|export-swebench
muxon gc                       # prune sessions idle for 14 days, with their shadow refs

muxon serve [flags]            # v1 stub or minimal JSONL; full protocol later

muxon version
muxon completion bash|zsh|fish
```

**Naming:** Research drafts used `cost-report`; the product command is **`muxon cost`** ([observability.md](./observability.md#cli-cost-report)).

Project development tasks live in a separate binary, `harness/cmd/muxdev`. With no arguments it opens a menu; `evals check`, `run`, `rerun`, `show`, `compare`, `table` and `models` take flags for scripts. It isn't released.

### `muxon run` flags (headless)

| Flag | Effect |
|------|--------|
| `-p`, `--prompt` | Goal text (required). |
| `--trust` | Honor project verify command, hooks, skills ([security](./security-and-policy.md#workspace-trust)). |
| `--verify-cmd` | Override detected verify command (argv vector; no shell). |
| `--permission` | `read-only` \| `edit` \| `full` (capped by user `max_permission`). |
| `--yolo` | Auto-approve within tier up to `max_permission`; enables `shell` in `full`. |
| `--model` | Force worker SKU, by its id or as `provider/model` from `muxon models list --all` (still uses router for classify unless `--no-router`). |
| `--no-plan` | Skip planning phase. |
| `--no-skills` | Don't offer [skills](./tools/skills.md) to the model. `--eval` implies it. |
| `--no-project` | Work without a project ([below](#without-a-project)). Prints the folder to stderr. |
| `--eval PATH` | Task file; append row to `.muxon/eval/results.jsonl`. |
| `--max-tool-rounds`, `--cost-budget-usd`, … | Override `[session]` caps for this run. |

Exit codes: [session-director.md](./session-director.md#exit-codes).

Interactive session inherits the same caps from `muxon.toml` and `~/.muxon/config.toml`; headless denies anything that would enter `blocked` except where the table allows `ask_user` to continue.

### Without a project

`muxon --no-project` starts a chat in a new, empty folder `~/.muxon/chats/<session>`. It shares no files with another session. `muxon resume --no-project` lists and continues these chats, also from the desktop app. They are not among the sessions of the current directory. The flag does not go with a path, `-C`, `--worktree`, `--uncommitted` or `--eval`, and ends with exit code 3 then. `[worktree] always` has no effect, and the `.env` of the current directory is not read. Such a folder can't be opened as a project. What the session knows is in [context-engine.md](./context-engine.md#no-project), and why it is trusted in [security-and-policy.md](./security-and-policy.md#chats-without-a-project).

A goal ends with "nothing to check" and exit code 0, unless `--verify-cmd` names a check. When the chat closes and no goal ran, its folder is removed.

### Incognito

`muxon --incognito` starts a chat without a project that leaves nothing behind in `~/.muxon`. Everything about it is in one folder for temporary files, which is deleted at the end ([storage and clean-up](./security-and-policy.md#incognito-chats)). The line at the bottom says "Incognito" all the time.

- `/exit` asks first if there are files in the folder: **k** keeps the chat open, **x** deletes them and closes. When the system ends muxon (SIGTERM, SIGHUP), nobody can be asked, and the folder is deleted.
- The flag does not go with a path, `-C`, `--worktree` or `--uncommitted`. With `--no-project` it changes nothing, because an incognito chat has no project anyway.
- `muxon resume --incognito` and `muxon run --incognito` are refused with a reason and exit code 3. There is nothing to resume, and a run has nobody to ask before its files are deleted.
- A model that is chosen in the chat is not the one that the next session starts with.

### Two sessions in one folder

When another session, also one of the desktop app, works in the same folder, `muxon` and `muxon run` print a warning that names it and continue. Two goals there can overwrite each other's changes. `/undo` is refused until the other goal ends. `muxon resume` does not open a session that is already open somewhere else, and ends with exit code 3. [How folders are compared](./desktop-plan.md#step-26--safe-beside-the-cli).

`muxon --worktree` avoids this. It makes a git worktree of the project and works there, so both sessions can go on at the same time. The project must be a trusted git repository with a commit. The branch and the folder are at the top of the chat, in `/session` and in what muxon prints at the end. `muxon resume` in the project finds the session and continues in the worktree. To get its changes, commit them there and merge the branch. [Details](./desktop-plan.md#step-42--worktrees-start).

With `always = true` under `[worktree]` in `~/.muxon/config.toml`, `muxon` and `muxon chat` do this without the flag. The setting does not count in a folder without git or in a worktree that muxon made, nor for `muxon run` and `muxon resume`. If the file can't be read, muxon says so and works in the folder.

`muxon worktrees` lists the worktrees of the repository, also those that other programs made, and marks the one you are in with `*`. It shows what the [Worktrees tab](./desktop-plan.md#step-48--worktrees-list) shows. With `--json` it prints one object per worktree. What could not be found out is `null` there, and `problems` says why. The exit code is 3 when the folder is not trusted or not in a git repository.

`muxon worktrees delete` deletes worktrees by branch or folder. `--merged` deletes those with nothing uncommitted and all commits in the main branch, and `--all` every one but the one you are in and locked ones. Branches stay. If uncommitted files or commits without a branch would be lost, it says so and asks for `--yes`. A worktree in which a session is open stays.

`muxon docs` lists the [documents](./documents.md) of the project, and with `--all` those of every project. The other commands take a document by its name, path or id, and say which ones fit when that is not clear. `open` shows the page until Ctrl+C. `remove` asks for `--yes` before it deletes a mock-up, and `export` for `--replace` before it replaces a file.

---

## Interactive layout (wireframe)

Bubble Tea TUI ([tech-stack.md](./tech-stack.md#cli--terminal-ui)). Not a pixel mockup — regions and what each shows.

### Default session (transcript mode)

```text
┌─ muxon ─ workspace: ~/src/myapp ─ worker: qwen3-coder@deepinfra ─ edit ─ trusted ─┐
│ fix the failing TestParse test                                                    │
├───────────────────────────────────────────────────────────────────────────────────┤
│                                                                                   │
│  [assistant] I'll search for the test and read the parser.                        │
│                                                                                   │
│  ▸ search  pattern="TestParse"  → 3 hits (truncated)                              │
│  ▸ read    pkg/parse_test.go:40-90                                              │
│  ▸ patch   pkg/parse.go  applied (exact)                                          │
│                                                                                   │
│  [harness] verify running: go test ./...                                        │
│  [harness] verify failed (exit 1) — 1 failure, log: .muxon/sessions/…/verify-2.log │
│                                                                                   │
│  [assistant] …                                                                    │
│                                                                                   │
├───────────────────────────────────────────────────────────────────────────────────┤
│ goal: change │ state: acting │ rounds 12/40 │ verify 2/6 │ $0.08 │ 420k in (310k  │
│ cached) / 18k out │ Ctrl+C pause · /help                                        │
├───────────────────────────────────────────────────────────────────────────────────┤
│ > _                                                                               │
└───────────────────────────────────────────────────────────────────────────────────┘
```

**Regions**

| Region | Content |
|--------|---------|
| **Header** | Binary version (on first open), workspace path, bound worker model, permission tier, trust. |
| **Transcript** | User messages, assistant text (streamed), tool lines (compact one-liners), harness lines (verify, trust, loop nudge, budget warn at 80%). |
| **Status** | Director state, caps, cost, cache hint; keyboard hints. |
| **Input** | Multiline; Enter submits; Shift+Enter newline (or meta configurable). |

Tool lines use a fixed icon (`▸`) and never dump full file bodies — details live in trace + optional `muxon trace export`.

### Approval (`blocked`)

```text
┌─ Approval required ───────────────────────────────────────────────────────────────┐
│ Run this command?                                                                 │
│   npm run build                                                                   │
│   in the project folder                                                           │
│                                                                                   │
│   1. Allow once   2. Allow this command for the session   3. Don't run it         │
│   4. Run commands and open sites without asking                                   │
└───────────────────────────────────────────────────────────────────────────────────┘
```

The question appears in the transcript and the user types a number. Any other text declines the command and goes to the model. A [site](./security-and-policy.md#site-approval) that the model wants to open is asked about in the same way. Trust-first-run uses a modal with a checklist (hooks, verify command, policy deltas).

### Planning (`planning` / `blocked`)

Plan renders in transcript; full body in `plans/<session-id>.md`. Approve modal: **accept plan** / **edit in $EDITOR** / **skip to acting**.

---

## Slash commands (interactive)

Parsed only in the input line (not passed to the model). Unknown `/foo` is sent as a normal user message.

| Command | Effect |
|---------|--------|
| `/help` | Short command list. |
| `/model [text]` | Switch the worker model. With no argument, open the [model picker](#model-picker). With text, suggest matching models. |
| `/abort` | Cancel goal (`cancelled`). |
| `/exit` | Quit muxon. `/quit` is the same command. |
| `/processes [name]` | List what the model runs in the background, or show the latest output of one. `/processes stop [name]` ends one ([process](./tools/process.md)). The footer shows how many run. Also `/ps`. |
| `/undo` | Undo the latest file changes; repeat to go further back ([session-director](./session-director.md#checkpoints--resume)). |
| `/escalate [on\|off]` | Use the stronger model for the next goal, or say why there is none ([model-router](./model-router.md#escalation-triggers)). The footer shows `next goal: <model>` until that goal starts. A second `/escalate`, `/model`, `/providers` or `/clear` cancels it. `off` also stops automatic escalation for the session, and `on` allows it again. |
| `/continue` | After `paused`, `failed` or a crash, resume the same history with fresh budgets and tool rounds. |
| `/cost` | Print session totals (same as status bar, more detail). |
| `/context` | Show how full the context window was at the last model call, and what filled it. The total is what the provider reported, or an estimate if it reported nothing. The parts are estimates, scaled to that total. A resumed session shows that of its last call. |
| `/session` | Copy the session id to the clipboard and print it with the trace path, and the branch and folder of its worktree, to hand to another agent. `/id` is the same command. If the clipboard is unavailable, the id is still printed. |
| `/compact` | Request context compaction now (director may still compact automatically). |
| `/trust` | Open trust UI for this workspace. |
| `/auto [on\|off]` | Switch [auto mode](./tools/shell.md): commands run and sites open without asking. Shift+Tab does the same, also while a goal runs. A command or site that already waits for approval is approved too, unless web content has entered the goal. The footer shows `auto`, or `auto paused` when the goal asks anyway because of web content. Refused when `max_permission` is below `full`. |
| `/design` | Start a goal that writes the [design file](./context-engine.md#design-file) of the project, or updates it if there is one. In a workspace that is not trusted it asks for trust first. Refused while a goal runs, and without a provider. |
| `/preview` | Open the page that the model [showed](./tools/preview.md) last in the user's browser, also after `muxon resume`. Prints the address, also if no browser can be started. |
| `/docs [number\|name]` | List the [documents](./documents.md) of the project, also those of its other sessions, or open one: in the user's browser, or in its own program if a browser can't show it. |
| `/picture [name]` | Open the picture that the model took last of a page, or the one with that name, in the user's program for pictures, also after `muxon resume` ([browser](./tools/browser.md#screenshots)). Also `/screenshot`. |
| `/paste` | Add the copied picture, or the copied picture files, to the next goal. `/paste drop` takes all of them back, and `/paste drop <name>` one ([pasting](#pasting-pictures)). |
| `/dictate` | Listen to the user, and write what they say into the prompt ([dictation](#dictation)). Also `/voice`. `/dictate download` gets the speech model. |
| `/permission read-only\|edit\|full` | Lower or raise tier within user cap (raising may prompt). |

To show the model a picture, drop it on the terminal, which writes its path, or type the whole path in the goal. The transcript names each picture that goes with it ([pictures](./context-engine.md#pictures)).

#### Pasting pictures

A terminal pastes only text, so muxon reads a copied picture from the clipboard itself. The chat names each one right away with its size, and the line above the input says how many go with the next goal. They stay if that goal can't be sent. `/clear` drops them.

| Way | Where it works |
|-----|----------------|
| `/paste` | In every terminal. Takes the picture even if the clipboard also has text. |
| Alt+V | The same as `/paste`, in terminals that send Alt keys. |
| Ctrl+V | Where the terminal passes it on, as most do on Linux and macOS. Windows Terminal keeps it for itself. It pastes text or a picture, by the [same rule as the desktop app](./context-engine.md#pictures). |
| The paste key of the terminal | Pastes text as before. Some terminals send an empty text when there is only a picture, and muxon then takes the picture. |

Over SSH the clipboard is on the other computer, so muxon says that instead of reading the wrong one. With X11 forwarding it works. On Linux it needs `wl-clipboard` on Wayland or `xclip` on X11, and names what is missing.

#### Dictation

Ctrl+R does the same as `/dictate`. While muxon listens, Ctrl+R or Enter ends the recording and Esc or Ctrl+C drops it. The text goes after what is in the prompt and is never sent on its own. A goal can't be sent while the text is being written. Without the speech model, muxon says what it would download and waits for `/dictate download`, which `/abort` stops. Over SSH the microphone is on the other computer, and muxon says so. See [how it works](./providers.md#dictation).

When the model shows a page, its address is a line of its own in the chat. It ends with muxon.

On exit, muxon stops what runs in the background, also the browser of the model, and prints the session id and trace path when the session ran a goal, so both can be selected in the terminal. SIGTERM and a closed terminal end it in the same way.

Future: `/resume`, `/checkpoint` — defer until loop is stable.

### Model picker

`/model` lists the models of all providers and [what they cost](./providers.md#lists-of-models-and-prices): first those of the connected provider, then those of the other ones that have a key, then those that need a key. Picking a model of another provider connects that one first. If it needs a key, muxon asks for it and then uses the picked model. `/model <provider>/<model>` does the same without the list. If the provider in use has a model of exactly that name, that one counts, and `/model <provider> <model>` picks the other. If a provider does not answer, muxon says so and shows the models that it knows.

**Ollama** needs no key. Choosing it in `/providers` lists the models installed on the machine, and the next session starts with the last one used. If Ollama isn't running then, the session starts without a provider instead of using a cloud one. `OLLAMA_HOST` sets another address.

**llama.cpp** needs no key either. It runs [model files](./providers.md#model-files-with-llamacpp) that the user adds. `/providers llamacpp <source>` adds one and connects. Choosing it in `/providers` without a model asks for one, and `a` there adds another. If a link has several models, a list opens. Downloads run in the background while the chat goes on, and `/abort` stops one when no goal runs. The new model is used at once, unless a goal runs or another model was chosen since.

- **Search:** typing filters the list. Terms are separated by spaces, ignore case, and must all appear in the model id or provider name, in any order. An exact id comes first, then matches on the id alone, then matches that need the provider name. `/model <text>` suggestions use the same search.
- **Keys:** ↑/↓ move, Enter switches, Backspace edits the search. Ctrl+S changes the order. Esc clears the search, and closes the picker when the search is empty.
- **Order:** the current model, then the other models of its provider, those with a known price first, then the other providers. A model whose price nobody states says "price unknown". Ctrl+S sorts the models of all providers together by name, then by token cost, then goes back. By cost, the lowest price for input tokens comes first, and then the lowest one for output tokens. Free models and those that a plan pays count as zero, and unknown prices come last. Models that need a key stay below the others. While searching, only an exact id goes before that order. The order lasts until muxon ends. The desktop app has the same orders below its providers, and `muxon models list --sort name|cost` prints them.
- **Non-chat models:** hidden when the provider marks them as such, through OpenCode's `type` field or DeepInfra's `metadata.tags`. The count line says how many are hidden and how many have no stated type. muxon never guesses the type from the name.
- **Size:** the list scrolls to fit the terminal. A short terminal drops the title and border. The interface needs at least 12 rows.

---

## What the user sees per director state

Maps [state machine](./session-director.md#state-machine) to UI:

| State | UI |
|-------|-----|
| `idle` | Empty transcript or “previous goal ended”; input focused. |
| `planning` | “Planning…” spinner; then plan markdown preview. |
| `acting` | Streaming assistant text; input disabled until turn ends. |
| `tooling` | Tool lines append; long tools show elapsed time. |
| `verifying` | Harness line “verify running…”; input disabled. |
| `escalating` | Banner “Escalating to &lt;model&gt; (reason)”. |
| `blocked` | Modal or inline prompt (approval, `ask_user`, interrupt). |
| `done` / `failed` / `cancelled` | Banner with outcome + reason; input accepts **new goal** (same session id, counters reset). |

Interrupts: [session-director.md](./session-director.md#interrupts-and-steering).

---

## Output modes

| Mode | Use |
|------|-----|
| **Human (default)** | Lipgloss-styled transcript; stderr for warnings. |
| **`--json`** | NDJSON on stdout: subset of trace events (`state.transition`, `tool.call`, `tool.result`, `verify.run`, `test.record`, `skill.skipped`, `design.skipped`, `session.end`) for CI parsers. |
| **Quiet** | Final line: `done` / `failed: verify_exhausted` + exit code. |

`muxon run --json` does not include prompt bodies in strict ZDR profile (same as trace export).

---

## First-run and `doctor`

Suggested flow:

1. `muxon doctor` — missing `DEEPINFRA_API_KEY` (or catalog provider), `rg` not on PATH, workspace not git (warning only).
2. `muxon auth login deepinfra` (or edit `~/.muxon/catalog.json`).
3. `cd myrepo && muxon` — trust prompt if `.muxon/hooks` or verify command present.
4. Type goal or `muxon run -p "…"` in CI with `--trust`.

`doctor` never prints secret values; it prints provider id, base URL reachability, and manifest role resolution.

---

## v1 vs later

| Ship in v1 | Defer |
|------------|--------|
| `chat`, `run`, `resume`, `doctor`, `cost`, `auth`, `models list/show`, `trust`, `trace export`, `eval run`, `version`, `completion` | `serve` full IDE protocol |
| TUI transcript (wheel and PgUp/PgDn scrolling) + approvals + status bar | Split panes, mouse clicks, themes beyond dark/light |
| Slash: `/help`, `/abort`, `/undo`, `/escalate`, `/cost` | `/checkpoint` UI |
| `models probe` (may be slow; progress UI) | `gc` automation in CI |
| `memory review` if memory tool ships | Rich `memory` TUI |

---

## Related

- [session-director.md](./session-director.md) — states, headless, interrupts  
- [observability.md](./observability.md) — trace path, cost, eval  
- [security-and-policy.md](./security-and-policy.md) — trust, tiers, `--yolo`  
- [tech-stack.md](./tech-stack.md) — cobra, bubbletea  
- [README.md](./README.md) — harness overview  
