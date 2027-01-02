<p align="center">
  <img src="docs/assets/logo.svg" alt="muxon: many models in, one agent out" width="480">
</p>

# muxon

A free, open-source coding agent that runs any model: open or frontier, hosted or on your own machine. Describe a change, and muxon searches your project, edits the files and runs your tests.

- **Any model, one tool.** Bring your own key, sign in with ChatGPT or OpenRouter, or run a local model with Ollama or llama.cpp. You need no muxon account.
- **Built for small models.** muxon keeps the context tight and repairs broken tool calls, so that a cheap model can do more of the work.
- **Checks before it says done.** muxon runs your project's own check, and tells you when it could not verify the work.
- **Costs in the open.** Each session shows its tokens and dollars.

muxon is young, and things still change between versions. It has a terminal app for Linux, macOS and Windows, and a [desktop app](#desktop-app) for Windows that you build yourself.

## Get started

### 1. Install

Download the archive for your system from the [newest release](https://github.com/angelrdavila/muxon/releases/latest), unpack it, and put `muxon` in a folder on your `PATH`.

Or install it with [Go](https://go.dev/doc/install) 1.26 or newer:

```bash
go install github.com/angelrdavila/muxon/harness/cmd/muxon@latest
```

### 2. Start it in your project

```bash
cd your-project
muxon
```

### 3. Connect a model

Type `/providers` and choose one. Ollama and llama.cpp run models on your machine, free and without a key. Then say what you want, such as "fix the failing test".

For scripts and CI, `muxon run -p "fix the failing test" --trust` does one goal without asking. Use `--trust` only in a project that you trust, because it lets muxon run that project's check.

### Desktop app

The desktop app runs the same agent in a window, with several sessions, diffs and documents side by side. It works on Windows only for now and has no installer yet, so you need Git and Go 1.26 or newer:

```bash
git clone https://github.com/angelrdavila/muxon.git
cd muxon/harness/desktop
go run .
```

The first start takes a while, because Go builds the app. Then connect a model in the settings.

With [Task](https://taskfile.dev/installation/), `task desktop` does the same from any folder of the repo, and `task desktop-build` makes `harness/desktop/muxon-desktop.exe` to keep.

## What it can do

- [Try your app in a browser](docs/guide.md#browser) and look at the result
- [Draw mock-ups](docs/guide.md#mock-ups) that look like your app, before you change real code
- [Work in a git worktree](docs/guide.md#two-sessions-in-one-project), so that two sessions don't get in each other's way
- [Follow your own procedures](docs/guide.md#skills) and [your design rules](docs/guide.md#designmd)
- [Switch to a stronger model](docs/guide.md#stronger-model) when the cheap one is stuck, and [stop at a limit](docs/guide.md#limits) that you set

The [user guide](docs/guide.md) has all commands and settings.

## Eval results

What each model scores with muxon, as the share of trials that passed. These are few trials, so a small gap between two models can be luck, and they don't compare muxon with other agents. [How evals work](evals/README.md) · [Public benchmarks](evals/harbor/README.md)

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
| opencode-go-deepseek-flash | opencode-go | swebench_multilingual@1.0 | 90% (9/10) | 10 of 300 | $0.0159 | 2027-01-02 | da45854 |
| qwen4-35b | deepinfra | swebench_multilingual@1.0 | 70% (7/10) | 10 of 300 | $0.0276 | 2026-12-29 | 67ff6a1 |

<!-- eval-results:end -->

`*` means that some checks or tasks haven't run yet, and `–` that none have. `muxdev evals` writes these tables from [`evals/results.jsonl`](evals/results.jsonl), so don't edit them by hand.

## Learn more

- [User guide](docs/guide.md)
- [What muxon is for](docs/product.md), and the paid [server for companies](docs/api/README.md)
- [How it works inside](docs/harness-architecture/README.md)
- [Changelog](CHANGELOG.md)

## Contributing

Contributions are welcome. [CONTRIBUTING.md](CONTRIBUTING.md) says how to set up, test and send a change. Report security problems in private, as [SECURITY.md](SECURITY.md) describes.

## License

Copyright 2026 Angel Davila. Licensed under the [Apache License 2.0](LICENSE).
