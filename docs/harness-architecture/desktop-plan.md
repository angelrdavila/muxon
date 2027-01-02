# Desktop app implementation plan

**Status:** In progress. The trial window (step 0.1) passed with workarounds, and its results are below. The first workable version is being built.

**Goal:** A free, open-source muxon desktop app, written only in Go, that runs the same agent engine as the CLI and adds what a terminal does badly: parallel sessions, diffs, a session list and cost over time.

**Stack:** [Wails](https://github.com/wailsapp/wails) v3.2.0 with [FluidUI](https://github.com/wailsapp/wails/blob/v3.2.0/docs/mpress/content/experimental/fluidui/index.md), its toolkit that draws the interface from Go with no HTML, JavaScript or web view. FluidUI is experimental, so Part 0 tests it before anything depends on it.

**Size:** 39 steps in six parts. Each step is one pull request, as in the [implementation plan](./implementation-plan.md), whose rules, step template and allowed-dependency policy also apply here. PR title: `[desktop P.N] short description`.

---

## Milestones

| | Part | You can |
|---|---|---|
| **DM0** | 0 — Trial | Decide whether FluidUI is good enough, on your own machine |
| **DM1** | 1 — Shared session logic | Notice nothing: the CLI works as before on shared code |
| **DM2** | 2 — Engine gaps | See live text and list past sessions in the CLI |
| **DM3** | 3 — Daily use | Do real work in the desktop app on Windows, from a local build |
| **DM4** | 4 — Beyond the CLI | Run several sessions at once in separate worktrees |
| **DM5** | 5 — Release | Install it on Windows, macOS and Linux, with updates |

Parts run in order. Steps 2.3 and 2.7 need nothing from Part 1 and can run beside it.

### First workable version

Sixteen steps give an app you can work in, before the rest is built. They are stacked pull requests, in this order: 0.2, 1.1 to 1.5, 2.1, 2.5, 2.7, 3.1 to 3.4, 3.6, 3.7 and 3.9. Step 3.5 came right after them, then the session list of 2.4 and 3.8.

Until the other steps are done:

- Windows only, from a local build
- Models are connected in the settings or in the CLI, and a new chat uses the last one
- Live text for one adapter, and full replies for the others
- Several sessions at once, but only one of them works in a folder. The sidebar lists the saved sessions of every project, and they cannot be renamed or searched
- The app does not start a goal in a folder where the CLI works. The CLI only warns

### Differences from the CLI

Both interfaces run the same harness and must behave the same ([rule](../../.agents/rules/interface-parity.mdc)). This table lists what only one of them has. A difference that is not here is a bug. A PR that adds or closes one changes this table.

| Ability | CLI | Desktop app | Plan |
|---|---|---|---|
| Keys from the project's `.env` | Yes | No | Step 2.3 |
| Continue a past session | `muxon resume` | No | Step 3.8 |
| Start over with an empty chat | `/clear` | No | Not planned yet |
| Continue a goal that paused or failed | `/continue` | No | Not planned yet |
| Use the stronger model for the next goal, or never | `/escalate` | No | Not planned yet |
| Keep background processes and the browser of the model while starting over | `/clear` | No, but a new session leaves them running in the one before | Not planned yet |
| Session id and trace path, for troubleshooting | `/session` | No | Not planned yet |
| Changed files and their diffs | No | Changes tab | Not planned yet |
| What an undo takes back, before it does | No, `/undo` does it at once and then names the files | Yes, at the undo icon of the newest reply | Not planned yet |
| Output of a check | Passed or failed only | Yes | Not planned yet |
| How long a check has been running | No, only that it runs and its command | Yes | Not planned yet |
| The model's task list | Single tool calls only | Yes | Not planned yet |
| Change a provider's settings, add or remove one, choose the models for all providers | By editing `catalog.json` | Settings | On purpose |
| A filter by provider in the list of models | By typing its name | A click on the provider | On purpose |
| Logos of the providers | No, a terminal shows their names | Yes | On purpose |
| Finish a [sign-in](./providers.md#sign-in-in-the-browser) with a browser on another computer | By pasting the address on which it ended | No, the browser must run on this computer. The address can be copied to another browser on it | On purpose |
| Sign out of a provider | `muxon auth logout`, which also deletes the saved key | "Sign out", and "Remove the saved key" on its own | On purpose |
| Read a PDF | In the user's program for PDF files | In the app | On purpose |
| Change the list of [documents](./documents.md) | `muxon docs`, outside a session | Menus beside the chat | On purpose |
| Pictures for a goal | By their whole path in the text, which dropping one writes, or pasted with `/paste` or a key. The chat names pasted ones, and `/paste drop` removes them | The same path, and pasted, dropped or chosen pictures are shown above the prompt, where they can be removed | On purpose |
| Several sessions at once | One in each terminal | Yes, up to six goals at a time | On purpose |
| A goal in a folder where another session works | Warns and starts | Refuses, and names the session | On purpose |
| Offer a worktree when another session works in the folder | Names `muxon --worktree` in the warning | Asks, and takes the text and pictures along | On purpose |
| When the worktree of a new session is made | At the start | With the first goal, so the place can be chosen in the open session | On purpose |
| Uncommitted changes in a new worktree | `--uncommitted` takes them along | No, it always starts from the last commit | On purpose |
| Start every new session in a worktree | By editing `config.toml`. The app's switch counts here too | Settings, General | On purpose |
| A worktree for a goal without a chat | No, `muxon run` works in the folder it is started in | Does not apply | Not planned yet |
| Archive or delete a saved session, with the folder of a chat [without a project](./cli.md#without-a-project) | No | Menu of the session | Not planned yet |
| A [file about a window that stopped responding](./observability.md#when-the-window-stops-responding) | No, it has no window | Yes | On purpose |
| Say that a goal waits for a [folder that doesn't answer](#folders-that-dont-answer), and cancel that | No, the terminal waits | Yes | Not planned yet |
| Commands for scripts and upkeep, such as `run`, `doctor`, `trace`, `eval` and `gc` | Yes | No | On purpose |

---

## What it looks like

```text
┌──────────────────┬───────────────────────────────────┬──────────────────────┐
│ muxon         ▾  │ Fix the login redirect            │ Changes  Terminal    │
│ + New session    ├───────────────────────────────────┤ Tasks    Cost        │
│                  │ You                               ├──────────────────────┤
│ website          │   Fix the login redirect          │ 2 files  +14 −3      │
│  ● Fix login     │                                   │ ▸ auth/redirect.go   │
│  ◐ Add search    │ muxon                             │ ▾ auth/login.go      │
│  ✓ Update deps   │   ▸ Read 3 files, searched 2      │   12   if next == "" │
│                  │   The redirect drops the query…   │   13 − return "/"    │
│ api              │   ┌─────────────────────────────┐ │   13 + return safe(n)│
│  ○ Rate limits   │   │ Run  go test ./auth         │ │                      │
│                  │   │ in   website/               │ │                      │
│                  │   │ Decline  Allow  This session│ │                      │
│                  │   └─────────────────────────────┘ │                      │
│                  ├───────────────────────────────────┤ [Undo last change]   │
│                  │ Ask muxon…                        │                      │
│ ⚙ Settings       │ model ▾   ask first ▾       Send  │ verify: go test ./…  │
└──────────────────┴───────────────────────────────────┴──────────────────────┘
  ● working   ◐ needs you   ✓ verified   ○ idle
```

---

## How it fits together

```text
   cmd/muxon  →  internal/ui/tui ─┐
                                  ├─→  internal/app  →  director, tools, verifier,
   desktop/   →  ui  →  state  ───┘    (new, shared)    provider, checkpoint, db
```

| Where | What |
|---|---|
| `harness/internal/app/` | New. Projects, sessions, providers, models, trust, approvals and undo. No interface code. The later `muxon serve` can use it too. |
| `harness/desktop/` | New module: the Wails app. |
| `harness/desktop/internal/state/` | What each screen shows, as plain Go. Never imports Wails, so it is tested without a window. |
| `harness/desktop/internal/ui/` | The FluidUI screens, and the only package that imports FluidUI. |
| `harness/desktop/internal/platform/` | Notifications, tray, updates and terminal processes. |
| `harness/internal/ui/tui/` | Keeps drawing the terminal. Its session logic moves to `internal/app`. |

If FluidUI fails us, only `desktop/internal/ui` is rewritten in React. The rest stays.

The app uses the same `~/.muxon` folder as the CLI: keys, models, trust and chat history. A chat started in one can be resumed in the other.

### The shared API

Names may change in review of step 1.1. The shape should not.

```go
package app

func Open(Options) (*App, error)
func (a *App) Projects(ctx context.Context) ([]Project, error)
func (a *App) Sessions(ctx context.Context, f SessionFilter) ([]SessionInfo, error)
func (a *App) OpenSession(ctx context.Context, o SessionOptions) (*Session, error)

func (s *Session) Send(goal string) error              // starts a run; ErrBusy while one runs
func (s *Session) Cancel()
func (s *Session) Answer(requestID string, a Answer) error // approval, question or trust
func (s *Session) Subscribe(func(Event)) (Snapshot, func()) // state now, then every change
func (s *Session) Changes(ctx context.Context) (ChangeSet, error)
func (s *Session) Undo(ctx context.Context) (UndoResult, error)
func (s *Session) Close() error
```

Events are plain data: text added, tool started and finished (with a call ID), request opened and closed, tasks, usage, verification, state and run finished. Plain data keeps the option of moving the engine into its own process later.

### Folders that don't answer

A project can be on a network drive that is slow or gone. Then each call of the system about its folder takes up to a minute, and a window that makes one on its thread is frozen for as long. So **nothing on the UI thread touches the folder of a project**, not even to ask if it exists.

- `harness/internal/reach` remembers what is known of a folder: whether it answers, its path without links, which folder it is, and whether git has a repository there. `Last`, `Same` and `Resolved` answer from memory. `Look` asks the system, in the background. Looks at one folder at the same time share one check, and no folder waits for another.
- The window draws with what is known, and again when an answer changes that. It looks when it opens, when the user comes back to it or shows a session, and when a goal starts or ends. It looks again every 10 seconds at folders that did not answer.
- A project that does not answer within 2 seconds stays in the list with its sessions and the note "Can't be reached now". The sessions are stored under the path without links, so `desktop.json` keeps that path for a project that is listed by another name.
- What needs the folder runs in the background: sending a goal, opening a project, trust. After 0.4 seconds, the window says what waits and has a button to cancel it. A second click does not start it twice.
- Before a goal starts, `internal/app` reads the project without the lock of the session, and `internal/claims` compares folders without its locks. So a folder that does not answer holds up neither other sessions nor other muxon programs.
- When the window closes, it waits up to about 6 seconds for work in such a folder.

The home folder of muxon is not part of this rule. If that is on a slow drive, the window is slow.

The tests check the rule. With the build tag `uithread`, each test of `desktop/internal/ui` fails if the window touches a file outside muxon's home folder on its thread, whichever code does it. Those in `drives_test.go` also let folders hang while they use the window. The tag needs a flag of the linker, because the tests replace a hook that Go keeps for itself:

```bash
go test -tags uithread -ldflags=-checklinkname=0 ./internal/ui
```

CI runs the tests of the app this way. A plain `go test ./...` runs those in `drives_test.go` with it.

---

## Decisions

| ID | Decision | Why |
|---|---|---|
| DD1 | Module path `github.com/angelrdavila/muxon/harness/desktop`, in `harness/desktop/` | Go only lets code under the harness path import its `internal/` packages. Tested: any other path fails to build. |
| DD2 | The desktop module has its own `go.work` and a `replace` to `../`. It is **not** added to the root `go.work`. | Wails needs newer versions of libraries the CLI also uses, and a shared `go.work` would change the CLI's versions. Tested with the engine and Wails: it builds this way, and `./harness/...` skips it. |
| DD3 | Wails is pinned to v3.2.0, from [a fork](https://github.com/angelrdavila/wails/tree/v3.2.0-embedded-webview-fix) with three fixes until Wails has them: [web pages on Windows](https://github.com/wailsapp/wails/pull/6951), [the mouse wheel](https://github.com/wailsapp/wails/pull/6952) and [long code blocks](https://github.com/angelrdavila/wails/pull/1). An upgrade is its own PR that repeats the Part 0 checks, and drops the `replace` once the release has all three. | FluidUI's API may change in any release. Without the fixes, web pages in the app stay empty on Windows, scrolling stops when earlier messages load, and a reply with a long code block freezes the window. |
| DD4 | The engine runs inside the app, not as a child process | Simpler. Four sessions ran at once this way in a test. The cost is that a crash in the engine closes the app, so step 4.1 contains panics and restores sessions. |
| DD5 | One running session per folder. More sessions in one project use git worktrees. | Two agents editing the same files overwrite each other, and today they share one temporary git index. |
| DD6 | Worktrees live in `~/.muxon/worktrees/<project>/<session>` | Inside the project, tools that search parent folders would find the main copy's settings. |
| DD7 | Database changes only add tables or columns with defaults | The app and the CLI share one database and can be different versions. An older CLI opens a newer database without complaint, so it must still work. |
| DD8 | The desktop app has the same version number and GitHub release as the CLI | One changelog and one release process. |
| DD9 | Windows first. macOS and Linux builds come in Part 5. | You use Windows, and FluidUI builds there without a C compiler. |
| DD10 | No telemetry. Crash logs stay on the machine. | Same promise as the CLI. |
| DD11 | A chat without a project works in `~/.muxon/chats/<session>`, one folder each | Every session needs a folder. In a shared one, chats would overwrite each other's files and block each other's undo. |
| DD12 | An incognito chat has a folder and a database of its own, outside `~/.muxon` | One folder can be deleted as a whole. With a condition at each place that saves something, a new one would leak. |

---

## Part 0 — Trial (DM0)

### Step 0.1 — Trial window
**Depends on:** nothing. Built on a throwaway branch and never merged.

**Build:** One window with a generated 500-message chat (Markdown, tool rows, diffs), a prompt box, an approval card, a diff and a PowerShell terminal. A real `director.Run` drives it, first scripted, then with a live model.

| Check | Pass |
|---|---|
| Long chat | With only the newest 40 or so messages loaded, scrolling stays at 60 fps. Loading earlier ones keeps your place. |
| Live text | Text arriving fast does not slow typing, scrolling or Stop |
| Typing | Fast typing loses or reorders no characters |
| Copying | Text can be selected and copied from replies, code, diffs and the terminal |
| Terminal | `go test`, a full-screen program and resizing all work |
| Access | Everything works by keyboard, and Windows Narrator reads messages, buttons and approvals |
| Displays | Sharp at 100%, 150% and 200%, and when moved between monitors |
| Stability | Two hours of use without a crash or hang. Near-zero CPU when idle. |

The first and third checks target open Wails bugs: [#6858](https://github.com/wailsapp/wails/issues/6858) measured about 20 fps with 500 messages and 60 with 40, on Linux, and [#6909](https://github.com/wailsapp/wails/issues/6909) reports keys handled out of order.

**Done when:** You have used it and we choose. If a check fails with no reasonable workaround, we switch the screens to React and Parts 1, 2 and most of 4 and 5 stay as written.

#### Results so far (December 29, 2026)

Measured on one fast Windows 11 PC. Slower computers are not tested.

| Check | Result |
|---|---|
| Long chat | **Pass with 40 to 80 messages:** about 65 fps, and loading earlier ones keeps your place. All 500 at once gives 29 fps. |
| Live text | **Pass.** About 64 fps, and keys show within 22 ms while text streams. |
| Typing | **Pass for normal text.** Letters mixed with arrows or Backspace less than about 20 ms apart can swap order (#6909). |
| Copying | **Pass with workarounds.** Not possible across two messages, or from the diff view. |
| Terminal | **Pass with workarounds.** Commands, paging, vim and resizing work. |
| Access | **Partly checked.** Tab reaches everything, but it cannot leave the terminal. Windows is given names for the buttons, tabs and tool rows, but replies as raw Markdown. Narrator itself is not tried. |
| Displays | Not tried |
| Stability | **Memory leak in FluidUI.** Idle CPU is 0.3% of one core, and nothing crashed. The two hours of use are not done. |

What the real app has to do because of this:

- **Leak:** FluidUI never frees a removed widget, because its `reuseOwn` drawing cache is never cleared. 24 rebuilds of a 500-message chat left 779 MB in use. A small fix to FluidUI held it at 90 MB. Wails' main branch still had the leak on December 29. The app clears that cache itself until Wails does.
- **Web pages on Windows:** Wails v3.2.0 loads a page in its embedded browser but never shows it, so Docs and Browser stay empty and nothing reports an error. Tests without a screen can't notice that. After an upgrade of Wails, open a mock-up in the real app.
- **Unloading messages:** Use `UI.Remove`, or rebuild the list. `UI.RemoveTree` lays out the whole window for each message, and removing 460 that way froze it for 4 seconds.
- **Loading messages:** Add 5 at a time while the user scrolls. 40 at once took up to 70 ms in a long chat, which is several frames.
- **Messages out of view:** FluidUI lays out, animates and describes every loaded message in each frame. Hide those far from the view, and keep their height.
- **Terminal on Windows:** Keep the pending line break when the console erases to the end of a row, drop device control replies, and add copy and paste. The trial has working code for all three.
- **Leaving the terminal:** Add a shortcut that moves focus out.
- **Diffs:** Build them from git's own output, because FluidUI's comparison gives up on a 3,000-line file. Offer a text view for copying.
- **Tables:** Handle the copy shortcut in the app when a table has focus.
- **Screen readers:** Give each reply a plain-text name.

### Step 0.2 — Decision record
**Depends on:** 0.1 passing.

**Files:** `adrs.md` (ADR-016), `cli.md` (remove "desktop app" from the non-goals), `tech-stack.md`, `README.md`, `docs/product.md`, `.agents/rules/muxon-context.mdc`, and the allowed dependencies in `implementation-plan.md`.

**Done when:** The docs no longer contradict this plan.

---

## Part 1 — Shared session logic (DM1)

Moves code and changes no behavior. The existing terminal tests must pass with only mechanical edits. Start after [PR #46](https://github.com/angelrdavila/muxon/pull/46) merges, because it also edits `director.go`.

### Step 1.1 — `internal/app` and running a goal
**Files:** `internal/app/{app,session,events}.go`, `internal/ui/tui/app.go`, `cmd/muxon/chat.go`

**Build:** `NewSession`, `Send`, `Answer`, `Cancel`, `Close` and `Subscribe`, from the TUI's `startGoal` and `runGoal`. A subscriber that joins mid-run gets the current state first.

**Tests:** Scripted run through `app` reaches `done`. Cancel mid-run. Late subscriber. Two sessions at once under `-race`.

### Step 1.2 — Typed tool events and requests
**Depends on:** 1.1

**Files:** `internal/director/`, `internal/tools/approval.go`, `internal/app/requests.go`

**Build:** Tool events carry a call ID, so two calls to the same tool can be told apart. Command approvals become typed requests, answered with `Decide`, instead of matched strings. The rules on when to ask stay the same.

**Tests:** Two overlapping calls to one tool. Every approval answer, including the rule that always asks after web content.

### Step 1.3 — Providers and models
**Depends on:** 1.1

**Files:** `internal/app/{providers,models}.go`, from `tui/{providers,model}.go` and `cmd/muxon/{chat,resume}.go`

**Build:** List, connect and choose providers and models, reconnect to the last one, and detect local servers. The list comes from the catalog, never from names in code.

**Tests:** Connect with a bad key. A provider the catalog has never heard of.

### Step 1.4 — Trust, permissions, undo and resume
**Depends on:** 1.2

**Files:** `internal/app/{trust,history,connection}.go`, from `tui/{auto,history}.go`

**Tests:** An untrusted project runs nothing. Undo with a conflicting edit. Resume after a crash.

### Step 1.5 — Tool descriptions
**Depends on:** 1.2

**Files:** `internal/app/describe.go`, from `tui/tools.go`

**Build:** Titles and one-line summaries for tool calls, as plain text. A tool it does not know still gets a readable title.

**Done when:** `internal/ui/tui` holds only drawing and key handling.

---

## Part 2 — Engine gaps (DM2)

### Step 2.1 — Live text, first adapter
**Depends on:** 1.1

**Files:** `internal/provider/types.go`, `internal/provider/openai/`, `internal/toolcall/`, `internal/director/`

**Build:** A request can carry a callback for text as it arrives. `Complete` still returns the full reply, so retries, accounting and parsing do not change. If a retry starts over, a reset event clears the partial text. If a server cannot stream, the failed attempt is in the trace and muxon falls back to the full reply.

Reasoning is separated from the answer while it streams, even when a tag is split across chunks. For models that write tool calls inside their text, show progress instead of raw JSON. The CLI shows live text.

**Tests:** Recorded streams with interleaved tool calls, a cut connection, a retry after partial text and a server that rejects streaming.

### Step 2.2 — Live text everywhere
**Depends on:** 2.1

**Build:** The Anthropic, OpenAI Responses and Ollama adapters. Each passes on its pieces like the first adapter does.

### Step 2.3 — Keys per project
**Files:** `internal/config/{dotenv,credential}.go`, `internal/subproc/`, `cmd/muxon/root.go`

**Build:** `.env` becomes a value held by each session instead of changing the whole process, so one project never uses another's keys. Commands the agent runs still receive the project's `.env` values, minus the keys muxon already removes.

**Tests:** Two projects with different keys for one provider, at the same time. A command sees its own project's `.env` and not the other's.

### Step 2.4 — Session list
**Depends on:** 1.1

**Files:** `internal/db/`, `internal/app/sessions.go`, `cmd/muxon/sessions.go`

**Build:** Title, project folder, worktree, last activity and archived state for each session. List, search, rename, archive and delete. The title is the start of the first goal until renamed. Adds `muxon sessions`.

**Built so far:** `app.Sessions` lists the sessions of a project, newest activity first, with title and last activity. It reads the database that the CLI and the desktop app share. `app.Open` opens one of them, also when `muxon gc` has removed its folder. Step 3.15 added the archived state, `app.Archive` and `app.Restore`, and step 3.17 added `app.Delete`.

**Still open:** Rename, search and the `muxon sessions` command.

An older database goes through one upgrade for each version, in order. An upgrade only adds tables, or columns that may stay empty or have a default, so the released CLI can go on using the database.

**Tests:** Upgrade from versions 1, 2 and 3. The previous release's CLI still reads and writes an upgraded database.

### Step 2.5 — What a session changed
**Depends on:** 1.1

**Files:** `internal/checkpoint/changes.go`, `internal/app/changes.go`

**Build:** `Changes` returns each changed file, and `Patch` its difference. The starting snapshot was retaken on every goal and written into the user's repository. It is now kept from the first goal, in the private snapshot repository that undo uses, so it also works in a folder that is not a repository. A failed snapshot is reported instead of ignored. If the `git` program is missing, changes come from undo checkpoints and are marked as possibly incomplete.

**Tests:** Two goals in one session. New, deleted, renamed, binary and very large files. A folder without git, and a computer without it.

### Step 2.6 — Safe beside the CLI
**Depends on:** 1.1

**Files:** `internal/filelock/`, `internal/config/`, `internal/security/trust.go`, `internal/app/session.go`

**Build:** A lock the system releases if the program dies. One session cannot be open twice. The desktop app will not start a second run in a busy folder, and the CLI warns but continues. `catalog.json`, `trust.json` and saved state are written under a lock and swapped in whole, so two programs cannot lose each other's changes.

**Built so far:** The locks. A session claims itself while it is open, and its folder while a goal runs. A claim is a small file in `$MUXON_HOME/claims` that the system unlocks when the program ends in any way, so nothing is stuck after a crash.

- Folders are compared as the system sees them, so links and upper or lower case don't matter. A folder inside another counts as the same one, unless it is a repository or worktree of its own.
- In a busy folder the desktop app refuses a goal and names the session that works there. `muxon` and `muxon run` warn and continue.
- `/undo` and Undo are refused in both while another session works in the folder.
- `muxon resume` and the app don't open a session that is open somewhere else.
- When the claims can't be written, muxon logs it and only compares the sessions of the same program.

**Still open:** Writing `catalog.json`, `trust.json` and saved state under a lock.

**Tests:** Two processes adding a provider at once. A killed process leaves no stuck lock.

### Step 2.7 — Commands from a windowed app
**Files:** `internal/subproc/`, `internal/workspace/`, `internal/checkpoint/`, `internal/session/`

**Build:** Every git and helper call goes through one function that hides console windows on Windows when muxon has no console of its own. On macOS and Linux, the app reads `PATH` from the user's login shell with a time limit, since an app opened from the desktop often gets a shorter one.

**Tests:** No direct `exec.Command` outside `subproc` in shipped packages. A slow or broken shell profile does not block startup.

### Step 2.8 — Live command output
**Depends on:** 1.2

**Build:** Output from commands and verification appears while they run, limited in size and with keys removed.

---

## Part 3 — Daily use (DM3)

### Step 3.1 — App shell
**Depends on:** 0.2, 1.1

**Files:** `desktop/{main.go,go.mod,go.work}`, `desktop/internal/{ui,platform}/`, `Taskfile.yml`, `.github/workflows/`. The icon and the installer files come in 5.1.

**Build:** Window, sidebar, light and dark themes, and an error message for a machine that cannot draw the interface. Logs and crashes go to `~/.muxon/desktop.log`, and [a window that stops responding](./observability.md#when-the-window-stops-responding) gets a file of its own. `ui/leak.go` clears the FluidUI map that leaks (see 0.1), through reflection, so no patched copy of Wails is needed. Its test fails when a new version changes that map. A Windows CI job builds it, runs its tests and reruns the engine's tests with the desktop module's library versions.

### Step 3.2 — Screen state
**Depends on:** 3.1, 1.5

**Files:** `desktop/internal/state/`

**Build:** Turns session events into rows. Groups live text into at most 20 updates a second, folds consecutive tool calls, and keeps only a window of messages loaded: about 30 around the place where the user reads, or as many as fill the window. Those a little out of view are hidden, and keep their height. Scrolling loads more at one end and unloads those far away at the other. What the user opened or typed in a message is there again when it loads again. New messages far below the user are loaded when the user gets there.

**Tests:** No window needed. A 5,000-message session, events in every order, and a snapshot that matches replaying all events.

### Step 3.3 — Chat
**Depends on:** 3.2, 2.1

**Build:** Messages, folded tool calls with details, reasoning, tasks, prompt box and Stop. A goal that cannot be sent stays in the prompt box; 3.8 keeps unsent text for each session. Each message has an icon that copies it. The newest reply also has one that undoes the last change of the session, after a popover has named the files. Links open only when clicked and only for web and mail addresses. Images from the web are never loaded. A call that took a picture of a page has a button that opens it.

### Step 3.4 — Open a project
**Depends on:** 3.1, 1.4

**Build:** Choose or drop a folder, recent projects, and the trust dialog with the same facts as the CLI. A new project joins the list at the bottom. Opening a project or a session keeps the order, and dragging a project by its grip changes it.

**Without a project:** "No project" is always at the top of the list, also before the first project. **+** beside it starts a chat in an empty folder that muxon makes ([CLI](./cli.md#without-a-project)). Its chats are listed below it and can be archived, restored and deleted. It can be collapsed, but not moved or removed. There is no trust question, no worktree and no design file. The Changes tab shows only what the chat changed, and the Worktrees tab says why it is empty. Deleting such a chat deletes its folder, and the question names the files in it. Code: `internal/app/noproject.go`, `internal/chatdir/`, `internal/db/chatfolder.go`.

**Incognito:** the button below "Open a project" starts a chat without a project that is deleted when it is closed ([CLI](./cli.md#incognito), [storage](./security-and-policy.md#incognito-chats)). If the open incognito chats include one without a goal, the button shows that one. A bar above the chat and the line in the sidebar mark it all the time. Switching to another session keeps it open, unlike other sessions in which nothing runs, because nothing could bring it back. **Close** in the bar, or **x** in the sidebar, asks first if there are files in its folder or if something runs. So does closing the window or quitting the app, for files. Code: `internal/app/incognito.go`, `internal/incognito/`, `desktop/internal/ui/incognito.go`.

### Step 3.5 — Connect a model
**Depends on:** 3.1, 1.3

**Build:** A settings page that opens from the sidebar and lists every provider the CLI offers, from the same code. It connects one, with a key saved to the system keychain, and has a searchable model picker. It changes what `catalog.json` can say about a provider, adds and removes custom endpoints, logs in to a muxon-server, and chooses the models for all providers. A chat without a model says where the settings are. Keys are never shown again or logged. Prices and capabilities of single models stay in `catalog.json`, and the page shows where that file is.

**Tests:** A provider and a protocol muxon has never heard of. A server that repeats the key in its error. A `catalog.json` that can't be read.

### Step 3.6 — Approvals and questions
**Depends on:** 3.3, 1.2

**Build:** Cards showing the exact command and folder as plain text. Decline, allow once or allow for this session. A card never takes keyboard focus, so Enter in the prompt box cannot approve a command. Auto mode is always visible while on, and shows when web content has paused it.

**Tests:** A card arriving mid-typing. A command containing Markdown, line breaks or control characters.

### Step 3.7 — Changes and undo
**Depends on:** 3.3, 2.5

**Build:** File list, diffs, next and previous change, show a file in its folder, and undo with its conflict message. The app does not open a changed file itself, because some systems run a script when it is opened. Opening it in your editor needs a setting, which comes in 3.10. Step 3.12 shows all of this in a panel beside the chat.

### Step 3.8 — Sessions
**Depends on:** 3.3, 2.4

**Build:** Sessions under each project, with status, search, rename, archive, delete with confirmation, and resume. A session open in the CLI says so.

**Built so far:** Each project shows its sessions, also those made in the CLI, and marks the open one. It shows the newest few and more on request. A click opens a session with its conversation, and the next goal continues it. "New session" starts another one in that project, which is in the list at once. A session that works goes on when the user opens another one, and the list shows what it does ([Step 4.1](#step-41--several-sessions-at-once)).

**Still open:** Rename, search, keeping unsent text of a session that is closed, and saying in the list that a session is open in the CLI.

### Step 3.9 — Status
**Depends on:** 3.3

**Build:** Model, context used, tokens, cost and the verification result with its output. Unverified work is never shown as passed.

**Built so far:** A ring at the bottom right of the chat shows how full the context is. A click opens what fills it, as `/context` does in the CLI. A session that is opened again shows it after its next model call.

### Step 3.10 — Settings, shortcuts and accessibility
**Depends on:** 3.3–3.9

**Build:** The other settings, including the editor that opens a file, a command palette, shortcuts for every main action, and labels for screen readers.

**Built so far:** The settings have a General page above the providers. Its first setting starts every new session in a worktree ([Step 4.2](#step-42--worktrees-start)). It is `[worktree] always` in `~/.muxon/config.toml`, so it counts for the CLI too. The app changes only that line and keeps the rest of the file with its comments. If it can't do that safely, it changes nothing and says which line to write.

**Done when:** You have used only the desktop app for a week of real muxon work, and its list of blocking problems is empty.

### Step 3.11 — Choose the model in the chat
**Depends on:** 3.3, 3.5

**Build:** The prompt box shows the model in use. A click opens one searchable list with the models of every provider, each under its provider and with its price, or "price unknown". Those of providers that need a key come last. Beside them are the providers with their [logos](./providers.md#user-provider-registry-catalogjson). A click on one shows only its models, and the search then looks only there. Each time the list opens, it shows all providers. Opening the list shows the models that muxon knows and asks [every provider](./providers.md#lists-of-models-and-prices) for its own, which costs nothing. Picking a model of another provider connects that provider first, and the old model stays in use if that fails. For a provider without a key, its settings open, and connecting there uses the picked model. A running goal keeps its model, so the choice then counts from the next goal on. Until then the prompt box shows both, as `<running model> · then <next model>`, also when a stuck goal switched to the stronger model. The settings use the same code, so both always agree.

**Tests:** Two providers with the same model name. A provider without a key, one that can't list its models, and one whose connection fails. A choice while a goal runs. A change in the settings and one in the chat.

### Step 3.12 — Panel and git changes
**Depends on:** 3.7

**Files:** `internal/git/`, `internal/app/`, `desktop/internal/ui/panel.go`, `desktop/internal/ui/changes.go`

**Build:** A panel beside the chat that opens, closes and keeps its width. It belongs to the window and has tabs, so that others, such as the terminal of 4.4, need one line to join. Each tab has an icon at the top right of the window, with its name as a tooltip. A click opens the panel at that tab, and a click on the icon of the open tab closes the panel. Ctrl or Cmd+J closes the panel, and opens it at the last tab. In a narrow window it gives way to the chat, or takes its place while you want to see it. Its first tab, Changes, compares the project with the last commit ("Uncommitted") or with the start of the session ("This session", with undo). muxon only reads from git, and only in a trusted folder. A project that is a part of a repository shows its own files only, and says so.

**Tests:** Real repositories: no commits, renames, conflicts, submodules, linked worktrees, odd file names, and settings that try to run a program.

### Step 3.13 — Files
**Depends on:** 3.12

**Files:** `desktop/internal/files/`, `desktop/internal/ui/files.go`

**Build:** The second tab of the panel, Files: the folders of the project, and below them one file at a time, read-only, with line numbers and colors. Copy the text or the path, and show the file in its folder. What git ignores is quiet. A file that can't be shown says why, and what is left out of a large folder or file is said too. A link that leads out of the project is not followed. The tab reads again after a goal, when it is shown, and with Refresh, and keeps the open folders and the open file. A file in Changes opens here with one click. Nothing is edited, and nothing is opened with another program. An untrusted project can be read, because no program runs.

**Tests:** Real folders: links, loops, pipes, no permission, odd names and encodings, very large folders, files and lines. A file that changes or goes away while it is open. Another project while a file is still being read.

### Step 3.14 — Browser
**Depends on:** 3.12

**Files:** `desktop/internal/state/address.go`, `desktop/internal/state/visits.go`, `desktop/internal/ui/browser.go`, `desktop/internal/ui/webview.go`

**Build:** A tab of the panel that shows a web page, mainly the app you are building on a local server. It is the system's web view. The page is untrusted: it has no connection to muxon, the model does not see it, and it ends when it is not on the screen, because even a hidden page can take the keyboard. Only sites that you entered open, by http or https. Each project has its own page, addresses and cookies, and nothing is kept after you quit. "Previous" and "Next" go through the addresses you entered, because FluidUI does not tell which links were followed. The pages of the model are in a tab of their own, Docs ([step 12.6](./design-plan.md#step-126--docs-tab)). It has its own web view, so that neither kind of page may lead to the other and you stay logged in to yours. No other part of muxon has a web view.

**Tests:** Addresses in every form that people type, a server that is down and then starts, a system without a web view, a change of project, and no address in the log. On a packaged macOS app, check that pages without https load, because the system blocks them unless `Info.plist` allows them. Dictation needs `NSMicrophoneUsageDescription` there too.

### Step 3.15 — Archive sessions
**Depends on:** 3.8

**Files:** `internal/db/`, `internal/app/sessions.go`, `desktop/internal/state/projects.go`, `desktop/internal/ui/`

**Build:** Each saved session has a menu, from a button on its line, a right click or the keyboard, that archives it. It leaves the list and nothing is deleted. A line under the project counts the archived sessions, lists them and can restore them. An open session that is archived says so. Archiving the open session shows a new one, and asks first while a goal runs. A new goal in an archived session restores it, also from the CLI.

**Tests:** Upgrades from every version, the statements of the last release in an upgraded database, archived sessions between listed ones, the same session id in two projects, archiving the open session with and without a running goal, and the menu by keyboard.

### Step 3.16 — Collapse the sessions of a project
**Depends on:** 3.8

**Files:** `desktop/internal/recent/`, `desktop/internal/state/projects.go`, `desktop/internal/ui/sessions.go`

**Build:** An arrow on the line of each project hides its sessions or shows them again, and the app remembers it for each project. Opening a project, a new session or one of its sessions expands it. A collapsed project that hides the open session is marked. Its sessions are not read until it is expanded, and the list says so while they are being read.

**Tests:** The state after a restart, every way to open something in a collapsed project, and a collapsed project that is removed and added again.

### Step 3.17 — Delete sessions
**Depends on:** 3.15

**Files:** `internal/db/delete.go`, `internal/session/delete.go`, `internal/checkpoint/forget.go`, `internal/app/sessions.go`, `internal/director/`, `desktop/internal/state/projects.go`, `desktop/internal/ui/`

**Build:** "Delete…" in the menu of each saved session, archived or not. One question names the session and says what is lost, also that a running goal stops. The conversation leaves the database, and the trace, the undo history and the refs of the session leave the project. Its files stay as they are. Deleting follows no links. Files go first and the database last, so whatever is left stays in the list and can be deleted again. When files can't be deleted, the app says which, and can also take the session off the list. Deleting the open session shows a new one. A goal in a session that was deleted elsewhere, such as in a CLI that has it open, ends and saves nothing.

**Tests:** Every table with rows of a session, also tables of a newer version. The same id in two projects, ids that are not a plain name, links at every level, and a failure at each step with a second try. A missing or read-only project, a computer without git, an archived session, the open session with and without a running goal, and a session that is deleted while a goal runs in it.

### Step 3.18 — Documents
**Depends on:** 3.14, [step 12.6](./design-plan.md#step-126--docs-tab)

**Read:** [documents](./documents.md)

**Files:** `internal/app/documents.go`, `internal/app/library.go`, `internal/db/documents.go`, `internal/preview/`, `internal/export/`, `internal/docx/`, `cmd/muxon/docs.go`, `internal/ui/tui/docs.go`, `desktop/internal/ui/docs.go`, `desktop/internal/ui/doclist.go`, `desktop/internal/ui/documents.go`

**Build:** The Docs tab lists the documents of the project, whichever session showed them, and opens each one in the app. "Documents" in the sidebar shows the same list for all projects over the chat, also when no project is open. Both have search, folders and a menu for each document: open in its default app, show in folder, copy the path, export, rename, move and remove. A type that the app can't show gets a card that says so, with a button for its default app. All pages come from one server for the whole app.

**Tests:** Documents of another session and of a worktree, a file that is gone, a type that no list knows, a menu and a question over an open page, a project that is not open, and the prompt that keeps the keyboard. In the real app, because tests without a screen can't see a web view: a mock-up, Markdown, PDF, Word, a picture and an unknown type.

---

## Part 4 — Beyond the CLI (DM4)

### Step 4.1 — Several sessions at once
**Depends on:** 3.8, 2.3, 2.6

**Build:** Background sessions with live status, and a limit on how many run at once. A panic in a session's own goroutine ends that session, not the app. After a crash, interrupted sessions are marked and can be resumed.

**Built so far:** Opening another session, a new one or another project asks nothing. A session with a goal, a background process or a browser goes on, and one with nothing running is closed. Choosing it again shows the same session, with its reply so far, its open question, its terminals and the text that was not sent.

- A dot in the list says that a session works, waits for the user, has ended a goal that the user has not seen, or only has something running in the background. A collapsed project shows the most urgent one.
- Up to six goals run at once (`app.MaxGoals`). One more is refused with a message, as is a second goal in a busy folder ([Step 2.6](#step-26--safe-beside-the-cli)). In a git repository, the app then offers a worktree ([Step 4.2](#step-42--worktrees-start)).
- Their commands have a lower priority than the window, and at most two long ones run at once, together with those of the CLI ([sharing the computer](./tool-runtime.md#sharing-the-computer)).
- Archiving or deleting a session asks before it stops something, also when the session is in the background. So does removing a project whose sessions run in the background, because that ends them.
- Closing the app ends all sessions at the same time, without a question.
- A panic in a goal ends that goal with an error in its chat, and the other sessions go on.

**Still open:** Marking interrupted sessions in the list after a crash. Opening one already says that it was interrupted.

**Tests:** Six scripted sessions under `-race`, with one that panics and one that is cancelled.

### Step 4.2 — Worktrees: start
**Depends on:** 4.1

**Files:** `internal/worktree/`, `internal/app/worktree.go`, `internal/db/worktree.go`, `internal/git/`, `desktop/internal/ui/worktrees.go`, `desktop/internal/ui/place.go`, `cmd/muxon/chat.go`

**Build:** "New session in a worktree" from the current branch, optionally with uncommitted changes. It is trusted only if its trust-related files match the trusted project's. Keys come from the project's `.env`. An optional setup command in `muxon.toml` installs dependencies, and runs only in a trusted project.

**Built so far:** In the desktop app, **+** beside a project opens a new session at once. Until its first goal, a choice below the prompt box says where it works: in the project folder or in a new worktree. Without git there is no choice. The menu of the project has "New session in a worktree", which opens one with that choice made. A setting makes it the choice for every new session. The worktree is made when the first goal is sent, and always from the last commit. The goal starts there with the same text, pictures, model and auto mode, also if the user has gone to another session meanwhile. If it can't be made, the text stays and the user can choose the folder. When a goal is refused because another session works in the folder, the app offers a worktree, and starts the goal there with the same text and pictures. In the CLI, `muxon --worktree` does it, with `--uncommitted` for the changes.

- **Where:** The worktree is in `~/.muxon/worktrees/<project>/<session>`, on a new branch `muxon/<session>` that starts at the current commit. If that name can't be used, the branch gets a similar one. The files, index, stash and branches of the project stay as they are.
- **Uncommitted changes:** They come along only with `muxon --uncommitted`. Changed, deleted and new files come along and are uncommitted there too. Files that git ignores do not. With an unfinished merge, only a start from the last commit is possible.
- **Submodules:** Those that the project has are there, as worktrees of their own repositories. Nothing is downloaded.
- **Errors:** A folder outside of a repository, one without a commit and a computer without git get a message that says so. Nothing of the worktree is left then.
- **Trust:** A worktree is made only of a trusted project. It is trusted too if `muxon.toml`, the check command, the instructions and the skills are the same. It may lack instructions and skills. Otherwise the usual question names what differs. When the user no longer trusts the project, the worktree is not trusted either.
- **Setup:** `[worktree] setup` in `muxon.toml` runs before the first goal ([config](./security-and-policy.md#worktree-setup)). If it fails, the chat shows its output, the model is told, and it runs again with the next goal.
- **`.env`:** In the CLI, a worktree without its own `.env` uses that of its project. The desktop app does not read `.env` at all yet ([differences](#differences-from-the-cli)).
- **History:** The project lists the session, marked with a branch. It opens again in its worktree, also with `muxon resume`. The chat starts with the branch and the folder, so the user can merge by hand.
- **Nothing is lost:** Archiving or deleting the session keeps the worktree and its branch. Only a worktree in which no goal ran, no terminal was opened and nothing changed is removed when its session closes.

**Still open:** Worktrees are not removed by `muxon gc`. The hook `post-checkout` of the repository does not run, because muxon runs no hooks.

**Tests:** Submodules, a repo with no commits, a branch already in use, and long paths on Windows.

### Step 4.3 — Worktrees: finish
**Depends on:** 4.2, 3.7

**Build:** Apply to the project, keep as a branch, or discard with confirmation. Applying never overwrites your own edits. It stops and lists the conflicts. Chat history stays after the worktree is removed.

### Step 4.4 — Terminal
**Depends on:** 3.12

**Files:** `desktop/internal/platform/shell*.go`, `desktop/internal/ui/terminal*.go`

**Build:** A Terminal tab in the panel of 3.12 with your own shell, in the folder of the project. It is yours: the agent neither reads nor types in it. A project can have several terminals. They keep running, with their output, while you look at something else, also at another project. Closing one, or the app, also ends the programs that were started in it. Each [process](./tools/process.md) that the agent runs in the background has a terminal of its own beside yours, to read and to stop, but not to type in. It belongs to the session: it goes on while another one is open, and is there again when the user comes back. The header shows how many run. A shell starts only in a trusted folder, because it can run programs from there. It gets the environment that the app was started with, without what muxon adds for itself, so this step does not need 2.3. New dependencies for terminal processes: `creack/pty` on macOS and Linux and `charmbracelet/x/xpty` on Windows, both already used by Wails.

**Tests:** A real shell in a real terminal: input and output, a new size, exit codes, programs that ignore the polite signal or outlive the shell, endless output, sequences and letters cut in two, a shell that can't start, and terminals that stay over a change of session and project. For processes: output, no typing, stop, a restart under the same name, leaving the session and coming back, and deleting it.

### Step 4.5 — Notifications and tray
**Depends on:** 4.1

**Build:** A notification when a session needs you, finishes or fails, only when its window is not in front. Clicking one opens the session. Commands cannot be approved from a notification. Closing the window during a run asks whether to keep working in the tray or stop.

### Step 4.6 — Cost over time
**Depends on:** 2.4

**Build:** Tokens and cost by day, project and model, from the local database. Models with unknown prices say so and never show $0.

### Step 4.7 — Opening things
**Depends on:** 3.4

**Build:** `muxon desktop [folder]` opens the app there. A second launch reuses the running app. Files can be dropped or picked with `@` in the prompt box.

### Step 4.8 — Worktrees: list
**Depends on:** 3.12, 4.2

**Files:** `internal/git/checkouts.go`, `internal/worktree/measure.go`, `internal/db/`, `internal/app/worktrees.go`, `desktop/internal/ui/worktreelist.go`, `cmd/muxon/worktrees.go`

**Build:** A Worktrees tab in the panel of 3.12, and `muxon worktrees` in the CLI. Both list every worktree of the repository, whichever program made it, and mark the one of the open session.

- **Uncommitted files** are counted as in the Changes tab, but for the whole worktree.
- **Commits not in the main branch** are compared with the default branch of each remote as of the last fetch, and with the local branch of that name. Without a remote, the branch of the repository's own folder counts. A branch that was squashed or rebased counts as merged when merging it would change nothing. Git before 2.38 can't tell that, and then its commits count as not merged.
- **Size** is that of all files, also those that git ignores. A worktree inside another one counts only for itself. "Changed" is when a file was last written, without those of git.
- **Sessions** are those that work in the worktree, also archived ones. The tab opens the last one.
- The list appears first. Status and size follow for each worktree, four at a time, and stop when the tab is hidden. The tab reads again after a goal, when it is shown, and with Refresh.
- Like Changes, it needs a trusted folder.

- **Delete:** In the app, a button in the row under the pointer, one below the list and the Delete key delete a worktree. "Delete worktrees…" deletes all, or only the merged ones: nothing is uncommitted, and the main branch has every commit. In the CLI, this is `muxon worktrees delete`.
  - A question says first what is lost. Branches and conversations stay, but sessions that worked there can't go on.
  - The repository's own folder, the worktree of the open session and locked ones can't be deleted. One in which any muxon program has a session open stays, and so does one with another worktree inside it that stays.
  - Merged ones are checked again right before they are deleted.
  - The folder is renamed first. If a program keeps that from happening, as on Windows, all of it stays.

**Tests:** Real repositories: deleting with submodules, work that is new since the list, and sessions that are open. Also linked, locked, missing and nested worktrees, no commits, a detached commit, submodules, a bare repository, several remotes, and merged, squashed, picked and reverted branches.

---

## Part 5 — Release (DM5)

### Step 5.1 — Windows installer
Per user, with no administrator prompt, so updates can replace the app. Tested on a clean Windows 11 machine and one without a GPU.

### Step 5.2 — macOS build
`.dmg` for people and `.zip` for updates, for Apple and Intel chips. Needs a Mac for testing.

### Step 5.3 — Linux build
AppImage, `.deb` and `.rpm`. Wails' default Linux build needs Ubuntu 24.04, Debian 13 or newer.

### Step 5.4 — Signing
Apple signing and notarization, Windows code signing, and a separate key that signs updates. Keys live only in GitHub's protected release secrets.

### Step 5.5 — Release workflow
The CLI releases first, as now. Desktop builds for each system are then added to the same release, so a desktop failure never blocks the CLI. The release check confirms that Wails' development remote control is absent.

### Step 5.6 — Updates
Uses Wails' updater with our own screen. It checks a signed file attached to the release, asks before installing and never restarts during a run. `.deb` and `.rpm` installs are told to use their package manager. Needs public releases.

**Tests:** A wrong signature, an interrupted download and an update on each system.

### Step 5.7 — Documentation
Install guide, feature list, known limits and how to report a problem with local logs.

---

## Risks

| Risk | Plan |
|---|---|
| FluidUI changes or is abandoned | Pinned version, one package that uses it, React as the fallback |
| Long chats are slow | Tested in 0.1: about 65 fps with 40 to 80 messages loaded, which is not smooth on a 144 Hz screen. So about 30 are loaded, also after scrolling far up, and those out of view are hidden. |
| FluidUI leaks memory when widgets are removed | Found in 0.1, with a small fix that works. The app clears the leaking map itself. Offer the fix to Wails. |
| Moving TUI logic breaks the CLI | Part 1 only moves code, in five small steps, with the current tests |
| Live text breaks tool calls on some servers | Recorded streams per adapter, and a logged fallback to full replies |
| Some computers or virtual machines have no usable GPU | Software drawing on Windows and Linux. macOS has none in FluidUI. |
| Agents lose work across worktrees | Applying never overwrites, and discarding always asks |

## Not included

A full code editor (FluidUI has none), phone apps, cloud sync, remote control, plugins, `muxon serve`, and editor integrations.

---

## Your choices

The plan uses the first option in each row unless you change it.

| Choice | Default | Alternative | Needed by |
|---|---|---|---|
| Where to start | Trial first, then Part 1 | Part 1 first, which helps the CLI even if the trial fails | Now |
| First system | Windows | All three from the start, which is slower and needs a Mac | 3.1 |
| Worktree location | `~/.muxon/worktrees` | Inside each project | 4.2 |
| Signing | Pay for Apple's developer program and a Windows signing service | Release unsigned, with system warnings on install | 5.4 |
| Repository | Public before updates ship | Stay private, with manual updates | 5.6 |
