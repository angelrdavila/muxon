# User guide

Commands, settings and features of muxon. To install it and start your first session, see the [README](../README.md#get-started).

## Commands

| Command | Description |
|---------|-------------|
| `muxon` / `muxon chat` | Start an interactive session |
| `muxon --no-project` | Chat [without a project](#without-a-project) |
| `muxon --incognito` | Chat without a project, and [keep nothing of it](#incognito-chats) |
| `muxon run` | Do one goal without a chat ([flags](#muxon-run)) |
| `muxon resume [session-id]` | Continue the newest session, or a named one. `--list` lists them |
| `muxon doctor` | Check keys, providers and `rg`. Never prints secrets |
| `muxon cost` | Tokens and dollars of the latest session |
| `muxon auth login <provider>` | Sign in in the browser if the provider offers it (OpenAI with a ChatGPT plan, OpenRouter), or save a key in the keyring. `muxon auth logout <provider>` undoes both |
| `muxon secrets` | List, add, replace, edit and remove the [secrets](#secrets) that the model can use without seeing them |
| `muxon models list --all [text]` | The models of all providers and what they cost. `--sort name` or `--sort cost` sorts them |
| `muxon models list\|show\|probe` | The models that muxon uses. `probe` tests one and writes a catalog snippet |
| `muxon models add <source>` | Run a model on your machine ([local models](#local-models)) |
| `muxon models local\|remove` | List the models that you added, or take one back |
| `muxon docs` | List the [documents](#documents) of the project. `--all` lists those of every project |
| `muxon worktrees` | List the [worktrees](#two-sessions-in-one-project) of the project |
| `muxon trust list\|add\|rm` | The projects that you trust |
| `muxon connect <address>` | Log in to a company [muxon-server](api/README.md) and use its models. `muxon disconnect` undoes it |
| `muxon trace record\|replay\|export` | Record a scripted replay file, load it, or export a trace without secrets |
| `muxon eval run\|report` | Run an eval task, and report the results |
| `muxon gc` | Drop the files and undo history of sessions idle for 14 days. Their conversations stay |
| `muxon completion bash\|zsh\|fish` | Shell completion |
| `muxon version` | Print the version |

Global flags: `-C` / `--directory`, `--json`, `-q` / `--quiet`, `-v` / `--verbose`.

## In a session

| Command | Description |
|---------|-------------|
| `/providers` | Connect a provider |
| `/model` | Choose a model |
| `/auto` or Shift+Tab | Auto mode: run commands, and open web addresses, also in a browser, without asking, except after web content. For every session, set `permission = "full"` under `[security]` in `~/.muxon/config.toml` |
| `/undo` | Undo the latest file changes |
| `/continue` | Go on after a limit or a failure |
| `/escalate` | Use the [stronger model](#stronger-model) for the next goal |
| `/context` | See how full the context of the model is, and with what |
| `/design` | Write or update [`DESIGN.md`](#designmd) |
| `/preview` | Open the last [mock-up](#mock-ups) in your browser |
| `/docs` | List the [documents](#documents) of the project and open one |
| `/picture` | Open the last screenshot that the model took of a page |
| `/paste`, Alt+V or Ctrl+V | Show the model a copied picture. Some terminals keep Ctrl+V for themselves. On Linux it needs `wl-clipboard` or `xclip` |
| `/dictate` or Ctrl+R | [Speak](#dictation) instead of typing |

You can also drop a picture on the session, or write its full path in a goal. The model must be one that sees pictures.

`/help` lists the commands, and [the CLI reference](harness-architecture/cli.md#slash-commands-interactive) explains each one.

### Dictation

Press Ctrl+R and speak, then press Ctrl+R or Enter. muxon writes what you said into the prompt, where you can change it before you send it. Esc cancels. In the desktop app, use the microphone beside the prompt.

Your voice never leaves your computer and is not saved. The first time, muxon asks before it downloads a speech model of about 1 GB, and llama.cpp if you don't have it. In the CLI, `/dictate download` does that.

On macOS, recording needs SoX or `ffmpeg`. On Linux it needs `parec`, `arecord` or SoX. To use another model or recorder, see [the details](harness-architecture/providers.md#dictation).

## `muxon run`

```text
muxon run -p "<goal>" [--trust] [--verify-cmd "..."] [--model <id>] [--max-tool-rounds N]
         [--cost-budget-usd X] [--permission edit|full|read-only] [--yolo] [--no-plan]
         [--no-skills] [--eval <task.json>] [--no-project]
```

| Flag | Description |
|------|-------------|
| `-p`, `--prompt` | Goal text (required) |
| `--trust` | Honor project verify command in the workspace |
| `--verify-cmd` | Override verify argv (whitespace-separated) |
| `--model` | Model to use: an id from the manifest, or `provider/model` from `muxon models list --all` |
| `--max-tool-rounds`, `--cost-budget-usd` | Per-run caps |
| `--permission`, `--yolo` | Tier / auto-approve within user `max_permission`; `--yolo` lets the model run commands, open web addresses and use them in a browser |
| `--no-plan` | Skip planning (v1 records only; no planning state) |
| `--no-skills` | Don't offer [skills](#skills) to the model |
| `--eval` | Append a row to `.muxon/eval/results.jsonl` after the run |
| `--no-project` | Work [without a project](#without-a-project), and print the folder that is used |

**Exit codes:** `0` done · `1` failed (verify/budget/caps) · `2` approval required · `3` setup, or done but not verified · `130` cancelled (SIGINT).

## Checking the work

After a change, muxon runs the project's tests. It finds the command for common projects, and asks when it finds none. To set it, and to run only the tests that a change affects, write in `muxon.toml`:

```toml
[verify]
command = "npm test"
affected_command = "npx jest --findRelatedTests {files}"   # or a command with {base}, the commit to compare with
filter_command = "npx jest {filter}"   # lets the model run single tests
timeout = "10m"
```

If the tests take longer than `timeout`, the model picks those that cover the change. The result then says so, and does not count as verified. See [how it works](harness-architecture/verifier.md#affected-tests-and-slow-suites).

## Models

### Keys

Connect a provider with `/providers`, `muxon auth login <provider>` or the settings of the desktop app. Or set its key in your environment, such as `DEEPINFRA_API_KEY`.

The CLI also reads the nearest `.env` at or above the current directory, stopping at the repo root. Shell variables win over the file. [`.env.example`](../.env.example) shows the names. The desktop app does not read this file yet.

`muxon run` uses the **worker** model from the models that muxon ships and your `~/.muxon/catalog.json`. See [providers](harness-architecture/providers.md).

### Local models

**Ollama** runs the models installed on your machine, free and without a key. Choose it in `/providers`.

**llama.cpp** runs GGUF models, and muxon installs it for you. `muxon models add <source>` takes a link to a model, such as its page on Hugging Face, a file, a folder, or the address of a server that runs already. `/providers llamacpp <source>` does the same in a session. See [the details](harness-architecture/providers.md#model-files-with-llamacpp).

### Stronger model

When the worker is stuck, muxon switches once per goal to a stronger model, which costs more. Set `"escalated": "<model id>"` in `~/.muxon/catalog.json` to choose it, or `max_escalations = 0` under `[session]` in `~/.muxon/config.toml` to never switch. In a chat, `/escalate` uses it for the next goal, a second `/escalate` cancels that, and `/escalate off` stops all switching for the session.

### Limits

One goal may use 2 million tokens, not counting input that the provider had cached. Set `token_budget` under `[session]` in `~/.muxon/config.toml` to change that, and `cost_budget_usd` to limit the cost as well. At a limit a chat pauses, and `/continue` or a new message goes on with a fresh budget. `muxon run` fails.

## Secrets

Save a password or token once, and the model can use it by its name without seeing the value:

```bash
muxon secrets add GH_TOKEN --description "GitHub, only reads"
```

muxon asks for the value without showing it, and keeps it in the keychain of your system. The desktop app has the same under **Settings > Secrets**. When the model runs a command that needs the secret, only that command gets it, as the environment variable `GH_TOKEN`.

- For a sign-in on a website, add `--site https://shop.example` (or fill in **Websites**). The model can then type the secret into a field of exactly that site, without seeing it. On any other site muxon refuses.
- muxon asks you before a command or a website gets a secret, and names both. This also holds in auto mode. You can allow the same command for the rest of the session. For a website on the internet it asks each time. `muxon run` can't use secrets.
- Allow only commands and websites that you trust. What gets a secret can send it anywhere.
- muxon replaces the value with `[secret:GH_TOKEN]` in what programs print, in what goes to the provider and in what it stores. It can't do that if a program changes the value before printing it. It takes no screenshot of a page that shows the value.
- Without a keychain, as on many servers and in WSL, muxon can't save secrets. It tells you so and never writes them to a file.

See [how it works and what it can't do](harness-architecture/secret-store.md).

## Browser

The model can try the app that it builds, in a Chromium browser that is installed on your machine, such as Chrome, Edge or Brave. It gets an empty profile, without your sign-ins, and no window. In `~/.muxon/config.toml`, `visible = true` under `[browser]` shows the window, and `path = "<program>"` names another browser. See [browser](harness-architecture/tools/browser.md).

## Skills

A skill is a procedure that the model loads when a task needs it, such as how to cut a release of your project. Put it in `~/.muxon/skills/<name>/SKILL.md` for all your projects, or in `.muxon/skills/<name>/SKILL.md` of one project that you trust:

```markdown
---
name: release
description: How to cut a release of this project
---

1. Run the checks ...
```

The model sees the name and description of each skill, and loads at most two per goal. See [the details](harness-architecture/tools/skills.md).

## DESIGN.md

A `DESIGN.md` in your project says how it looks: colors, type, spacing, components and the tone of the text. When there is one, muxon tells the model to read it before it changes something that you see. `/design` lets the model write the file from your code, or update it. When it is done, muxon shows you the file. It is yours to edit, and an update keeps what you wrote.

To use another file, name it in `muxon.toml`:

```toml
[design]
file = "docs/look.md"
```

## Mock-ups

Ask for one before you change real code: "Mock up a new settings page". The model reads how your app looks and writes an HTML page that looks like it. In the terminal, muxon prints the address, and `/preview` opens it in your browser. The desktop app shows it beside the chat, in the Docs tab. Say what to change, and the open page follows. Without a `DESIGN.md`, muxon offers once to write it first.

Before the model is done, it has to look at its page and fix what is wrong. muxon gives it pictures of the page, wide and narrow, and lists text that is cut off and content that sticks out. This needs Chrome, Edge or another [browser](harness-architecture/tools/browser.md#which-browser) like them. Without one you still get the mock-up, but nothing checks how it looks.

A mock-up looks like your app but does not run its code. It works for any project, also for one without a web page. The files are in `.muxon/mockups/`, stay out of your commits, and `/undo` covers them. The page can't load anything from the internet. See [the details](harness-architecture/tools/preview.md).

## Documents

Every mock-up, report or other file that the model shows you becomes a document of the project, whichever session made it. In the desktop app, the Docs tab beside the chat lists them and opens them in the app: web pages, Markdown, Word, PDF, pictures, sound, video and text. Other types open in their own program. "Documents" in the sidebar shows those of all your projects. In the terminal, use `/docs` or `muxon docs`.

You can search, add files of your own, rename documents and sort them into folders. That changes only the list and never moves a file in your project. Ask for a Word file or a PDF, or export a document yourself. A PDF needs Chrome, Edge or another [browser](harness-architecture/tools/browser.md#which-browser) like them.

Mock-ups are not in your commits, so muxon keeps them in `~/.muxon/documents/` and gives each session a copy. A mock-up from a worktree is still there when the worktree is gone. See [the details](harness-architecture/documents.md).

## Without a project

To ask something, or to get a script or a document made, you don't need a project. In the desktop app, click **+** beside "No project" at the top of the sidebar. In the CLI, run `muxon --no-project`. `muxon resume --no-project` continues the last of these chats, and with `--list` it lists them.

Each chat works in an empty folder of its own, `~/.muxon/chats/<session>`, and has all tools. muxon does not read a project, its `AGENTS.md` or its git state there, and runs no tests at the end, unless you give `muxon run` a `--verify-cmd`. Your own settings, `~/.muxon/AGENTS.md` and your skills still count. muxon doesn't ask whether you trust the folder, because it made it. Commands still need your approval as everywhere else.

What muxon made is in the Files tab, and its menu has "Show in folder". If you delete such a chat, its folder goes too, and the question says which files that are. Copy what you want to keep first. Archiving and `muxon gc` keep them.

## Incognito chats

An incognito chat is a chat without a project of which muxon keeps nothing. In the desktop app, click **Incognito** below "Open a project". In the CLI, run `muxon --incognito`. The chat is marked as incognito for as long as it is open.

It works in a new folder for temporary files. The conversation, the trace, the undo history, pasted pictures and the list of its documents are there too. When you close the chat, all of it is deleted. If muxon or you made files in the folder, muxon says how many and where, and you can keep the chat open to copy them. You can't resume an incognito chat.

- **Undo** works while the chat is open.
- **Switching** to another session in the desktop app keeps the chat open. It stays in the sidebar, below the button, until you close it there or close the app. The app asks before it deletes files.
- **After a crash**, or if the computer is turned off, the folder stays until muxon starts again. Then muxon deletes it without a question. The same goes for files that another program still uses when you close the chat.

What you choose in the chat counts only for the chat: the model, auto mode and commands that you allow for the session. A key or a sign-in that you add, and what you change in the settings, stay as always. So do [secrets](#secrets) that you save there. The chat can use your secrets, but muxon keeps nothing about that.

**What can remain.** muxon deletes only what it keeps itself. These are not in its hands:

- The model provider gets your messages, and keeps them as its terms say.
- Files that were changed outside the folder of the chat stay changed.
- Commands, servers and programs can write where they want, such as caches, logs or a history. So can a program or browser in which you open a file or a page of the chat.
- What you copied is on the clipboard, and your terminal may keep what it showed.
- The system can have parts of the memory in its swap file, and special tools can sometimes bring back deleted files.
- While the chat is open, `~/.muxon` has a note with its random id and the place of the folder. The log of the desktop app says what failed, without details. `desktop.log` gets no report if the app crashes then.

## Two sessions in one project

Two sessions that edit the same files get in each other's way. In a git repository, a session can have a worktree instead: a copy of the project on a branch of its own. It starts from the last commit. Start one with `muxon --worktree`, and add `--uncommitted` to take your uncommitted changes along. In the desktop app, click **+** beside the project and choose "New worktree" below the prompt box. The worktree is made when you send the first goal. The chat shows the branch and the folder. To get the changes, commit them there and merge the branch.

To start every new session in a worktree, turn that on under Settings, General in the desktop app, or in `~/.muxon/config.toml`. It counts for the CLI and the desktop app. `muxon --worktree=false` then works in the folder itself.

```toml
[worktree]
always = true
```

To see which worktrees a project has, run `muxon worktrees`, or open the Worktrees tab beside the chat in the desktop app. Both list every git worktree of the repository, also those that other programs made, with its uncommitted files, the commits that are not in your main branch yet, its size and its last session.

To delete a worktree in the desktop app, point at it and click the trash button. "Delete worktrees…" at the bottom deletes all of them, or only those that are merged. In the terminal, use `muxon worktrees delete` with a branch or a folder, `--merged` or `--all`. Uncommitted files in a deleted worktree are lost, but its branch stays.

Files that git ignores, such as installed dependencies, are not in a new worktree. A command in `muxon.toml` can make them:

```toml
[worktree]
setup = "make deps"
```

## When the desktop app stops responding

When its window stops responding for about 2 seconds, the desktop app writes what it was doing to `desktop-freeze-<time>.txt` in `~/.muxon`, and a second file if it is still stuck after about 10. The time in the name is in UTC. The files are there even if you have to end the app. Attach them to your bug report, with `desktop.log` or `desktop.previous.log` from the same folder if you can.

The files stay on your computer, and muxon keeps the last 10. They list the functions that were running, with the version of the app and your system, and hold none of your chats, files or keys. If you built the app yourself, they also have the paths of its source code on your computer, which can include your user name. Read `desktop.log` before you share it, because errors in it can name your files.

## Environment variables

| Variable | Default | Purpose |
|----------|---------|---------|
| `MUXON_HOME` | `~/.muxon` | Folder for your settings, the projects you trust, and `muxon.sqlite`, the chat history of all your projects |
| `MUXON_TRUST` | — | Set to `1` to trust the workspace, same as `--trust` |
| `MUXON_SCRIPTED_PROVIDER_FILE` | — | A JSON file of canned model replies for tests and demos. Replaces the model when set |
| `DEEPINFRA_API_KEY` and others | — | [Keys](#keys) of the providers |
