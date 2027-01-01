<p align="center">
  <img src="docs/assets/logo.svg" alt="muxon: many models in, one agent out" width="480">
</p>

# muxon

Monorepo for **muxon**: a free, open-source, CLI-first coding agent harness that runs any model from any provider (open or frontier, hosted or local) from one place, optimized for the weakest model so it holds up on all of them (verify-gated `finish`, local JSONL traces). Product overview: [docs/product.md](docs/product.md).

| Path | What it is |
|------|------------|
| [`harness/`](harness/) | Go module — `muxon` CLI and all runtime code |
| [`docs/harness-architecture/desktop-plan.md`](docs/harness-architecture/desktop-plan.md) | Plan for the desktop app, which is being built |
| [`docs/harness-architecture/design-plan.md`](docs/harness-architecture/design-plan.md) | Plan for `DESIGN.md` and mock-ups of the user's app |
| [`docs/`](docs/) | Architecture specs, research, benchmarks |

**Status:** Milestones **M0**, **A** (headless), **B** (TUI), **C** (replay and local eval report), and **D** (release stubs) are in the tree. Scripted `muxon run` and `muxon chat` can fix [`go-failing-test`](harness/testdata/fixtures/go-failing-test). Live model-matrix scoring and probe thresholds are still open. See [implementation plan](docs/harness-architecture/implementation-plan.md).

---

## Prerequisites

- **Go 1.26+** ([install](https://go.dev/doc/install))
- **Git**
- Optional: **ripgrep** (`rg`) makes the `search` tool faster; muxon falls back to a built-in search without it

---

## Get started

### Clone and build

```bash
git clone https://github.com/angelrdavila/muxon.git
cd muxon
```

The repo uses a [Go workspace](go.work); harness code lives under `harness/`. You can stay at the **repo root** for most commands.

**Task shortcuts** (optional, works on Windows, macOS, and Linux; install from [taskfile.dev](https://taskfile.dev/installation/)):

```bash
task                # list tasks
task build          # → harness/muxon (harness/muxon.exe on Windows)
task install        # → Go's bin folder, so `muxon` runs from any directory
task muxon -- version
task test
```

**Make shortcuts** (optional; on Windows, `winget install ezwinports.make`):

```bash
make help
make build          # → harness/muxon
make install        # → Go's bin folder, so `muxon` runs from any directory
make muxon ARGS=version
make test
```

**Go directly** (same as above, no Make):

```bash
go run ./harness/cmd/muxon version
go build -o harness/muxon ./harness/cmd/muxon
go test ./harness/...
```

Equivalent from inside `harness/`:

```bash
cd harness
go build -o muxon ./cmd/muxon
go test ./...
```

### Environment

| Variable | Default | Purpose |
|----------|---------|---------|
| `MUXON_HOME` | `~/.muxon` | Config, catalog, trust store, and `muxon.sqlite`, the chat history of all your projects (tests should set this to a temp dir) |
| `MUXON_SCRIPTED_PROVIDER_FILE` | — | Path to a JSON file of canned model responses (CI / demos; overrides BYOK when set) |
| `MUXON_TRUST` | — | Set to `1` to trust the workspace (same as `--trust`) |
| `DEEPINFRA_API_KEY` (etc.) | — | Provider keys per embedded `models.yaml` / `~/.muxon/catalog.json` |

`muxon` also reads the nearest `.env` at or above the current directory, stopping at the repo root. Shell variables win over the file. To set it up, copy [`.env.example`](.env.example) to `.env` and fill in your keys.

---

## Install

Download the archive for your system from the [newest release](https://github.com/angelrdavila/muxon/releases/latest) (Linux, macOS and Windows, `amd64` and `arm64`), unpack it, and put `muxon` in a folder on your `PATH`. [CHANGELOG.md](CHANGELOG.md) says what changed.

With Go 1.26 or newer, you can install the latest release from source. This puts `muxon` in Go's bin folder:

```bash
go install github.com/angelrdavila/muxon/harness/cmd/muxon@latest
```

You can also [build it yourself](#clone-and-build).

## Commands (milestone D)

| Command | Description |
|---------|-------------|
| `muxon` / `muxon chat` | Interactive TUI |
| `muxon run` | Headless agent session |
| `muxon resume [session-id]` | Continue the newest session, or a named one |
| `muxon doctor` | Keys, providers, `rg` on PATH (never prints secrets) |
| `muxon cost` | Token and USD totals from the latest session trace |
| `muxon trust list\|add\|rm` | Workspace trust store under `MUXON_HOME` |
| `muxon models list\|show\|probe` | Merged manifest; probe writes a catalog snippet |
| `/providers` in a session | Connect a provider. **Ollama** runs the models installed on your machine, free and without a key |
| `muxon models add <source>` | Run a model on your machine with [llama.cpp](docs/harness-architecture/providers.md#model-files-with-llamacpp), which muxon installs. The source is a link to a GGUF model, such as its page on Hugging Face, a file, a folder, or the address of a server that runs already. `/providers llamacpp <source>` does the same in a session. `muxon models local` lists them, and `muxon models remove` takes one back |
| `/auto` or Shift+Tab in a session | Auto mode: run commands, and open web addresses, also in a browser, without asking, except after web content. For every session, set `permission = "full"` under `[security]` in `~/.muxon/config.toml` |
| `/design` in a session | Write or update [`DESIGN.md`](#designmd), the file that says how your project looks |
| `/preview` in a session | Open the last [mock-up](#mock-ups) in your browser |
| `/docs` in a session, or `muxon docs` | List the [documents](#documents) of the project and open one. `muxon docs --all` lists those of every project |
| A picture dropped on a session, or its full path in a goal | Shows the model what you mean. Needs a model that sees pictures |
| A copied picture, with `/paste`, Alt+V or Ctrl+V in a session | The same. Some terminals keep Ctrl+V for themselves. On Linux it needs `wl-clipboard` or `xclip` |
| `/picture` in a session | Open the last screenshot that the model took of a page |
| `muxon auth login <provider>` | Sign in in the browser if the provider offers it (OpenAI with a ChatGPT plan, OpenRouter), or save a key in the keyring. `muxon auth logout <provider>` undoes both |
| `muxon connect <address>` | Log in to a company [muxon-server](docs/api/README.md) and use its models; `muxon disconnect` undoes it |
| `muxon trace record\|replay\|export` | Scripted replay file, load it, or redact a trace |
| `muxon eval run\|report` | Local basket row and aggregate report |
| `muxon gc` | Drop the files and undo history of sessions idle for 14 days. Their conversations stay |
| `muxon completion bash\|zsh\|fish` | Shell completion |
| `muxon serve` | Exits 3; IDE protocol is not in this build |
| `muxon version` | Print build version |

`muxdev` is a separate CLI for work on this repo, starting with evals against a chosen provider and model. `go run ./harness/cmd/muxdev` opens a menu. See [evals/README.md](evals/README.md#the-loop).

The eval tasks are listed in [evals/README.md](evals/README.md#tasks).

Global flags: `-C` / `--directory`, `--json`, `-q` / `--quiet`, `-v` / `--verbose`.

### `muxon run`

```text
muxon run -p "<goal>" [--trust] [--verify-cmd "..."] [--model <id>] [--max-tool-rounds N]
         [--cost-budget-usd X] [--permission edit|full|read-only] [--yolo] [--no-plan]
         [--no-skills] [--eval <task.json>]
```

| Flag | Description |
|------|-------------|
| `-p`, `--prompt` | Goal text (required) |
| `--trust` | Honor project verify command in the workspace |
| `--verify-cmd` | Override verify argv (whitespace-separated) |
| `--model` | Force worker model id from manifest |
| `--max-tool-rounds`, `--cost-budget-usd` | Per-run caps |
| `--permission`, `--yolo` | Tier / auto-approve within user `max_permission`; `--yolo` lets the model run commands, open web addresses and use them in a browser |
| `--no-plan` | Skip planning (v1 records only; no planning state) |
| `--no-skills` | Don't offer [skills](#skills) to the model |
| `--eval` | Append a row to `.muxon/eval/results.jsonl` after the run |

**Exit codes:** `0` done · `1` failed (verify/budget/caps) · `2` approval required · `3` setup, or done but not verified · `130` cancelled (SIGINT).

**Provider:** Without `MUXON_SCRIPTED_PROVIDER_FILE`, `muxon run` uses the **worker** role from merged `models.yaml` + `~/.muxon/catalog.json` (BYOK). Set the provider’s `api_key_env` in your environment.

**Stronger model:** when the worker is stuck, muxon switches once per goal to a stronger model, which costs more. Set `"escalated": "<model id>"` in `~/.muxon/catalog.json` to choose it, or `max_escalations = 0` under `[session]` in `~/.muxon/config.toml` to never switch. In a chat, `/escalate` uses it for the next goal, a second `/escalate` cancels that, and `/escalate off` stops all switching for the session.

**Limits:** one goal may use 2 million tokens, not counting input that the provider had cached. Set `token_budget` under `[session]` in `~/.muxon/config.toml` to change that, and `cost_budget_usd` to limit the cost as well. At a limit a chat pauses, and `/continue` or a new message goes on with a fresh budget. `muxon run` fails.

**Browser:** the model can try the app that it builds, in a Chromium browser that is installed on your machine, such as Chrome, Edge or Brave. It gets an empty profile, without your sign-ins, and no window. In `~/.muxon/config.toml`, `visible = true` under `[browser]` shows the window, and `path = "<program>"` names another browser. See [browser](docs/harness-architecture/tools/browser.md).

### Skills

A skill is a procedure that the model loads when a task needs it, such as how to cut a release of your project. Put it in `~/.muxon/skills/<name>/SKILL.md` for all your projects, or in `.muxon/skills/<name>/SKILL.md` of one project that you trust:

```markdown
---
name: release
description: How to cut a release of this project
---

1. Run the checks ...
```

The model sees the name and description of each skill, and loads at most two per goal. See [the details](docs/harness-architecture/tools/skills.md).

### DESIGN.md

A `DESIGN.md` in your project says how it looks: colors, type, spacing, components and the tone of the text. When there is one, muxon tells the model to read it before it changes something that you see. `/design` lets the model write the file from your code, or update it. When it is done, muxon shows you the file. It is yours to edit, and an update keeps what you wrote.

To use another file, name it in `muxon.toml`:

```toml
[design]
file = "docs/look.md"
```

### Mock-ups

Ask for one before you change real code: "Mock up a new settings page". The model reads how your app looks and writes an HTML page that looks like it. In the terminal, muxon prints the address, and `/preview` opens it in your browser. The desktop app shows it beside the chat, in the Docs tab. Say what to change, and the open page follows. Without a `DESIGN.md`, muxon offers once to write it first.

Before the model is done, it has to look at its page and fix what is wrong. muxon gives it pictures of the page, wide and narrow, and lists text that is cut off and content that sticks out. This needs Chrome, Edge or another [browser](docs/harness-architecture/tools/browser.md#which-browser) like them. Without one you still get the mock-up, but nothing checks how it looks.

A mock-up looks like your app but does not run its code. It works for any project, also for one without a web page. The files are in `.muxon/mockups/`, stay out of your commits, and `/undo` covers them. The page can't load anything from the internet. See [the details](docs/harness-architecture/tools/preview.md).

### Documents

Every mock-up, report or other file that the model shows you becomes a document of the project, whichever session made it. In the desktop app, the Docs tab beside the chat lists them and opens them in the app: web pages, Markdown, Word, PDF, pictures, sound, video and text. Other types open in their own program. "Documents" in the sidebar shows those of all your projects. In the terminal, use `/docs` or `muxon docs`.

You can search, add files of your own, rename documents and sort them into folders. That changes only the list and never moves a file in your project. Ask for a Word file or a PDF, or export a document yourself. A PDF needs Chrome, Edge or another [browser](docs/harness-architecture/tools/browser.md#which-browser) like them.

Mock-ups are not in your commits, so muxon keeps them in `~/.muxon/documents/` and gives each session a copy. A mock-up from a worktree is still there when the worktree is gone. See [the details](docs/harness-architecture/documents.md).

### Two sessions in one project

Two sessions that edit the same files get in each other's way. In a git repository, a session can have a worktree instead: a copy of the project on a branch of its own. It starts from the last commit. Start one with `muxon --worktree`, and add `--uncommitted` to take your uncommitted changes along. In the desktop app, click **+** beside the project and choose "New worktree" below the prompt box. The worktree is made when you send the first goal. The chat shows the branch and the folder. To get the changes, commit them there and merge the branch.

To start every new session in a worktree, turn that on under Settings, General in the desktop app, or in `~/.muxon/config.toml`. It counts for the CLI and the desktop app. `muxon --worktree=false` then works in the folder itself.

```toml
[worktree]
always = true
```

To see which worktrees a project has, run `muxon worktrees`, or open the Worktrees tab beside the chat in the desktop app. Both list every git worktree of the repository, also those that other programs made, with its uncommitted files, the commits that are not in your main branch yet, its size and its last session.

Files that git ignores, such as installed dependencies, are not in a new worktree. A command in `muxon.toml` can make them:

```toml
[worktree]
setup = "make deps"
```

### Scripted M0 demo (fix the sample fixture)

1. Copy the fixture somewhere safe (the harness mutates the tree):

   ```bash
   cp -R harness/testdata/fixtures/go-failing-test /tmp/go-failing-test
   ```

2. Write the scripted responses (same sequence as [`scripted.FixtureFix`](harness/internal/provider/scripted/fixture.go)) — or export them once from a small Go snippet / test helper.

3. Run:

   ```bash
   export MUXON_SCRIPTED_PROVIDER_FILE=/path/to/script.json
   export MUXON_HOME="${TMPDIR:-/tmp}/muxon-home"
   cd harness
   go run ./cmd/muxon run -p "fix the failing test" --trust --directory /tmp/go-failing-test
   ```

4. Inspect the trace (session id is timestamped; `muxon cost` reads the latest):

   ```text
   /tmp/go-failing-test/.muxon/sessions/<session-id>/trace.jsonl
   ```

   Expect `verify.run` (passed) and `session.end` with `outcome` `done`.

---

## Eval results

What each model scores with muxon. Every `muxdev evals` run updates these tables from [`evals/results.jsonl`](evals/results.jsonl), so don't edit them by hand.

<!-- eval-results:start -->

**Small checks, by section**

| Model | Provider | All | edit | search | tools | react | finish | compact | history | Cost per trial | Last run | muxon |
|---|---|---|---|---|---|---|---|---|---|---|---|---|
| qwen4-35b | deepinfra | 99% (92/93) | 100% (21/21) | 100% (15/15) | 100% (15/15) | 93% (14/15) | 100% (9/9) | 100% (6/6) | 100% (12/12) | $0.0002 | 2026-12-29 | 8b193ad+edits |

**Full tasks, by area**

| Model | Provider | All | edit | search | planning | verify | Cost per trial | Last run | muxon |
|---|---|---|---|---|---|---|---|---|---|
| claude-haiku-5-5 | anthropic | 100% (16/16) | 100% (4/4) | 100% (6/6) | 100% (7/7) | 100% (7/7) | $0.0127 | 2027-01-01 | e1ebce7+edits |
| claude-sonnet-5-6 | anthropic | 100% (16/16) | 100% (4/4) | 100% (6/6) | 100% (7/7) | 100% (7/7) | $0.14 | 2027-01-01 | e1ebce7+edits |

**Public benchmarks**

| Model | Provider | Benchmark | Passed | Tasks run | Cost per trial | Last run | muxon |
|---|---|---|---|---|---|---|---|
| qwen4-35b | deepinfra | swebench_multilingual@1.0 | 70% (7/10) | 10 of 300 | $0.0276 | 2026-12-29 | 67ff6a1 |

<!-- eval-results:end -->

Each score is the share of trials that passed, from the newest run of each check or task. `*` means that some of them haven't run yet, and `–` that none have. With few trials, a gap between two models can be luck. The date and muxon version are those of the newest run in the row. [How evals work](evals/README.md).

Public benchmarks are graded by hidden tests that others wrote, and muxon can't use the web in them. A score from a few of the tasks is only a rough guide. [How to run them](evals/harbor/README.md).

---

## Contributing

Contributions are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) says how to set up, test and send a change. Report security problems in private, as [SECURITY.md](SECURITY.md) describes.

From the repo root:

```bash
make fmt test vet    # or: gofmt -w harness/ && go test ./harness/... && go vet ./harness/...
make lint            # golangci-lint in harness/
```

Lint (optional, matches CI):

```bash
cd harness
golangci-lint run
```

GitHub Actions runs the tests, vet, lint and build on Linux, macOS and Windows for each pull request, once the repository is public.

---

## Documentation

| Topic | Link |
|-------|------|
| Architecture index | [docs/harness-architecture/README.md](docs/harness-architecture/README.md) |
| Implementation plan & milestones | [docs/harness-architecture/implementation-plan.md](docs/harness-architecture/implementation-plan.md) |
| CLI & TUI (target) | [docs/harness-architecture/cli.md](docs/harness-architecture/cli.md) |
| muxon-server (paid, installed in a company's own network, separate private repo) | [docs/api/README.md](docs/api/README.md) |

---

## License

Copyright 2026 Angel Davila. Licensed under the [Apache License 2.0](LICENSE).
