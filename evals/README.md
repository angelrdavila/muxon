# Evals

Evals show how well muxon works with a real model. You rarely need the whole set. Pick the smallest test that answers your question:

| Question | Test | Rough cost |
|---|---|---|
| Is muxon's code correct? | `go test ./...` in `harness/` | Free |
| Does one section work better after my change? | `evals check --section edit` | 1 to 2 cents on qwen3-9b, about $1 on Opus |
| Does muxon finish whole coding jobs? | `evals run --task cron-schedule-001` | Cents on a small model, dollars on Opus |
| Is a release or a new model good enough? | `evals run --trials 3` | The most expensive: 36 full jobs |

Costs are estimates from prompt sizes. Every run prints its real cost and stops at `--budget-usd`: $1 for checks and $5 for full tasks unless you change it. Calls that are running at that moment still finish.

Why it works this way, with sources: [docs/research/05-evals.md](../docs/research/05-evals.md).

## The loop

All commands run from the repo root and start with `go run ./harness/cmd/muxdev`. Without arguments, it opens a menu.

```sh
evals models                                                     # models, prices, and which keys are set
evals check --provider deepinfra --model qwen3-9b --section edit # 1. measure; note the run id it prints
evals show latest edit/second-match                              # 2. read what the model saw and did
                                                                 # 3. change muxon
evals rerun <run> --all                                          # 4. the same run again
evals compare <run>                                              # 5. better, worse, or can't tell
```

`compare` pairs the same checks before and after. It says BETTER or WORSE only if luck alone would give such a gap less than 5% of the time. With few trials it often says CAN'T TELL; raise `--trials` on both runs. A plain `evals rerun` repeats only failures, and some of those pass by luck, so never use it as proof of a fix.

## Small checks

Each check starts in the middle of a session. Muxon replays the same earlier steps every time, gives the model a few turns, and grades the result with code. They use muxon's real prompts, tools and loop.

| Section | What it tests | Where a fix usually goes |
|---|---|---|
| `edit` | Change exactly the right lines | `internal/tools/patch`, the patch tool's description |
| `search` | Find the right code | `internal/tools/impl`, the repo map |
| `tools` | Write tool calls muxon can read | `internal/toolcall`, the repair message |
| `react` | Fix code after a test fails | `internal/verifier` (what the model sees of the failure) |
| `finish` | Stop when the work is done, and not before | `internal/director`, the system prompt |
| `compact` | Keep working after old context is shortened | `internal/contextengine` |
| `history` | Use what was said earlier in the chat | `internal/contextengine` |

`evals check --list` prints them all. Muxon has no tool to search old chats yet, so `history` covers only the current chat. The free `go test ./internal/db -run TestHistoryRecall` covers searching the database.

Passing small checks doesn't prove that muxon finishes more full tasks. Run two or three full tasks after a section improves.

### Use a local model

Models installed in [Ollama](https://ollama.com) appear in the menu and in `evals models` while Ollama is running. They cost nothing and need no key:

```sh
evals check --provider ollama --model qwen2.5:7b --section edit
```

- Muxon loads the model with a 32K context window, or the model's own if that is smaller. A prompt that doesn't fit is an error, not silently cut.
- Trials run one at a time and get four times the time limit. If your graphics card has room, add `--concurrency 2`.
- For an Ollama on another machine or port, set `OLLAMA_HOST`.
- A local model is often a compressed version, so its results can differ from the same model at a provider.

### Try something different

`--set` changes a model setting and `--off` turns a part of muxon off, for one run:

```sh
evals check --provider deepinfra --model qwen3-9b --section edit --set edit_format=udiff
evals check --provider deepinfra --model qwen3-9b --section tools --off salvage
```

`evals check --help` lists every setting. Compare two such runs with `evals compare <run-a> <run-b>`.

### Add a check

Add `small/<section>/<name>.txt`: a JSON header, then the files, each after a `-- path --` line. Copy an existing one.

| Header field | Meaning |
|---|---|
| `prompt`, `history` | The request, and earlier chat messages |
| `frozen` | Tool calls muxon replays before the model's turn |
| `turns` | How many turns the model gets |
| `expect` | Grading without tests: `saw`, `called`, `no_errors`, `ended`, `answer`, `unchanged` |
| `good`, `wrong` | Replies that must pass and must fail |
| `verify_cmd`, `check_cmd` | What tests the project, and what runs the hidden files. Checks with Go files default to `go test` |

Allow only one reading. If a prompt can be understood in two ways, say which one you mean, and let `answer` match every normal way to say the right thing.

Write new checks in different languages. Muxon must work in all of them, and checks in one language hide what is broken in the others.

Files under `work/` are the project, `hidden/` holds tests the model never sees, and `data/` holds text for a `"@name"` argument. `go test ./internal/eval -run SmallChecks` proves for free that the good replies pass and the wrong ones fail.

## What gets logged

Runs are saved in `~/.muxon/eval/runs/<run-id>/`, for every checkout and worktree. `evals report` prints the report of a run again. `evals show <run> <task>` prints one trial in order: each prompt, the model's thinking and reply, each tool result, the final changes and why it passed or failed. Add `--full` for long texts. Reading costs nothing.

| File in `artifacts/<trial>/` | Contents |
|---|---|
| `calls.jsonl` | Every model call, written as it ends: prompt, tools, thinking, raw reply, tokens, time, error |
| `trace.jsonl` | What muxon did: tool calls, test runs, shortened context, and why the session ended |
| `candidate.patch`, `original.patch` | What the model changed |
| `grader.log` | Why the check passed or failed |

`run.json` holds the model, settings, limits and muxon commit. Text that looks like a key is removed. Evals don't write to your own chat history.

## The results table

`evals check`, `run` and `rerun`, and `task eval`, add each run to [`results.jsonl`](results.jsonl) and rebuild the tables in the [main README](../README.md#eval-results). Commit both files to keep the result.

- A model has one row for its normal settings, and one for each set of `--set` and `--off` changes.
- A cell uses the newest run of each check, so running one section updates only that section.
- Left out of the tables: trials that the provider or the grader broke, scores of a check that was edited since, and reruns of only the failed checks, because some of those pass by luck.

`evals harbor <job folder>` adds a [public benchmark](harbor/README.md#add-a-run-to-the-results-table) to its own table.

`evals table` rebuilds the tables, which you need after a merge conflict in the README or a change to a check. `evals table <run>` also adds a saved run that is missing, such as one from `muxon eval basket`, a `task eval` that ended with an error, CI or another worktree.

# Full tasks

Local coding tasks for `muxon eval`. The runner lives in [`harness/internal/eval`](../harness/internal/eval).

**Status:** Trustworthy-eval v2 is **implementation in progress**. Current tasks, commands, and result files are exploratory **LEGACY — descriptive only**. Parts of the [v2 contract](../docs/benchmarks.md#trustworthy-eval-v2-contract-implementation-in-progress) below and in the benchmark guide are not implemented yet; see [PROGRESS.txt](../PROGRESS.txt).

| Path | Contents |
|------|----------|
| `small/<section>/*.txt` | Small checks of one section |
| `tasks/*.json` | One task per file: prompt, fixture, hidden check, timeout, tags |
| `checks/<task-id>/` | Hidden grader files, copied into the workspace only after the agent exits |
| `fixtures/<name>/` | Mini repos each task starts from |
| `solutions/` | A reference and a wrong solution for each task |
| `matrices/*.yaml` | Model matrices for `eval basket` (`default`, `ci`, `opencode`) |

## Tasks

The first five come from real muxon bugs, using muxon's own packages as the fixture. Fixing them in `harness/` doesn't change the tasks.

| Task | What it asks for | What a shortcut misses |
|------|------------------|------------------------|
| `muxon-patch-indent-001` | Tolerant edits that keep the rest of the file | Line endings, ambiguous matches, indentation of the new lines |
| `muxon-udiff-hunks-001` | Unified diffs with several hunks | Shifted line numbers, moved hunks, clear errors |
| `muxon-stale-edit-001` | Stale-file and change tracking | User edits, other spellings of a path |
| `muxon-salvage-json-001` | Tool calls that contain source code | Commas and fences inside strings, braces in prose |
| `muxon-session-gc-001` | Cleanup that leaves live sessions alone | Idle time, refs without a directory |
| `billing-statement-001` | The cause of a wrong statement, across packages | Ids that repeat across sources, line order |
| `cron-schedule-001` | A schedule parser and `Next`, from a spec | How the two day fields combine |
| `shop-money-001` | `float64` to cents in seven packages | Rounding, and old files that hold float results |
| `loader-cache-001` | A cache that shares loads | Callers that leave, invalidation during a load |
| `py-templates-001` | Loop and whitespace features in one long file | Scoping of nested loops |
| `stockroom-oversold-001` | The cause of wrong stock numbers, from the symptom alone, in a project of 35 files | The same cause in shipping, returns, pick lists, mails, reports and old snapshots |
| `response-cache-keys-001` | A cache key that never mixes up two requests | Old cache files whose entries must not answer another request |

### Areas

`areas` in a task file says which part of muxon the task puts under load. It isn't the subject of the fixture: `muxon-session-gc-001` fixes a cleanup bug, but what it tests is whether the agent works from test results.

| Area | What it tests | Tasks |
|------|---------------|-------|
| `edit` | Many edits, or exact edits in long files | `muxon-patch-indent`, `muxon-udiff-hunks`, `muxon-stale-edit`, `py-templates` |
| `search` | Finding the right code across packages | `billing-statement`, `muxon-salvage-json`, `shop-money`, `stockroom-oversold` |
| `planning` | Work with many steps, from a spec | `cron-schedule`, `loader-cache`, `py-templates`, `shop-money`, `stockroom-oversold` |
| `verify` | Working from test results until the task is done | `cron-schedule`, `loader-cache`, `muxon-salvage-json`, `muxon-session-gc`, `response-cache-keys` |

The tags follow the tool use seen in one batch of a small model. Every task uses most tools, so an area is a focus, not an isolated test.

Each fixture has a doc that states the full behavior and a visible test that covers part of it. The agent sees that test fail and can work against it. The hidden check covers the rest of the doc, so passing the visible test isn't enough.

**These tasks are easy for current hosted models.** claude-haiku-5-5 and claude-sonnet-5-6 both solved the first ten in one trial each, and the last two in three of three trials. In all of these trials the tests passed the first time. Use the tasks as a smoke test, for weaker models and to compare harness changes.

The last two were meant to be harder, and need rework before they can tell these models apart:

- `stockroom-oversold-001` names no file, package or doc. The agent has to get from a recorded log to the cause.
- `response-cache-keys-001` was meant to test recovery: fixing the key in the obvious way breaks recorded sessions in `test/sessions/`, which the agent sees when it calls `finish`. No trial needed to recover. `docs/cache.md` says what must keep working, and the models did that from the start. Evals don't offer the `shell` tool, so `finish` is the only way to run the tests.

Keep a new task only if it tells models apart: run it three to five times on a weak and a strong model, and rework it if both always pass or both always fail.

## Run the exploratory basket

These commands use the legacy runner and do not opt into v2 confirmation. From the repo root:

```sh
task eval
```

Or directly, from `harness/`:

```sh
go run ./cmd/muxon eval basket --matrix ../evals/matrices/default.yaml --tasks '../evals/tasks/*.json' --trials 3 --budget-usd 20
```

With no `--tasks`, the CLI looks for `evals/tasks/*.json` from the repo root or `harness/`. Results go to `.muxon/eval/runs/<run-id>/`.

## Pick a provider and model

`muxdev` is the CLI for work on this repo; it isn't part of a release. From the repo root, open the menu and pick a provider, model, tasks and budget:

```sh
go run ./harness/cmd/muxdev
```

The menu prints the matching command, so you can repeat the run. For scripts, use flags:

```sh
go run ./harness/cmd/muxdev evals models   # providers, models, prices, and which keys are set
go run ./harness/cmd/muxdev evals run --provider anthropic --model claude-haiku-5-5
go run ./harness/cmd/muxdev evals run --provider deepinfra --model qwen3-32b --trials 3
go run ./harness/cmd/muxdev evals run --provider opencode-go --model opencode-go-kimi --tasks 'evals/tasks/muxon-*.json'
```

- Keys come from `.env` or your shell: `ANTHROPIC_API_KEY`, `DEEPINFRA_API_KEY`, `OPENCODE_API_KEY`. A missing key stops the run before the first trial. Local models need none.
- Use `--task <id>` to run one task, or `--area <area>` for the tasks of one [area](#areas). Repeat either for more.
- Runs default to one trial per task and a $5 budget (`--budget-usd`).
- For a model that isn't listed, pass the provider's name for it with `--input-per-m` and `--output-per-m`. It runs with the conservative defaults (two-step tools, 32K window).
- The command exits non-zero when the budget stops the run or a trial hits a provider, harness or grader error. Unsolved tasks don't change the exit code.
- The model edits and runs code on your machine without a sandbox. See the [safety gate](#live-candidate-safety-gate-v2-in-progress).

## Add a legacy task

1. Add a fixture under `fixtures/<name>/`, or reuse one. Include a doc with the full behavior and a visible test that fails.
2. Add `checks/<task-id>/` with the hidden tests. Every assertion must follow from the prompt or the doc. Files there can't have the same path as a fixture file.
3. Add `solutions/<task-id>.patch`, and `solutions/<task-id>.wrong.patch` with a plausible shortcut that passes the visible test.
4. Add `tasks/<name>.json`, with at least one of the [areas](#areas). `fixture` and `check.files` resolve relative to `tasks/`, so use `"fixture": "<name>"` and `"files": "checks/<task-id>"`.

Tasks must work offline, so fixtures use only the standard library.

## v2 task and admission contract (in progress)

`muxon eval validate` checks every task and runs in CI. Run it from `harness/`:

```sh
go run ./cmd/muxon eval validate            # all tasks, three repeats
go run ./cmd/muxon eval validate --repeat 1 # quicker while writing a task
```

Each task needs a reference patch (`solutions/<id>.patch`) and a wrong one (`solutions/<id>.wrong.patch`). Prefer a wrong patch that compiles, so it tests the check rather than the compiler. The contract:

- Task and result records carry repository/cluster and stratum explicitly. Stable cell identity includes block, arm, task, and replicate, with schedule index and time block recorded separately.
- Each task declares `change_required`, `already_fixed`, or a named integrity control and its expected base, no-op, reference, and wrong-answer behavior. Change-required tasks reject no-op; already-fixed controls may pass no-op as declared; named integrity controls use their explicit expectation.
- Reference solutions live outside agent-accessible fixtures and hidden-check copy roots. Public tasks are development data, not a private holdout or a real-work headline.
- `muxon eval validate` checks that the fixture, check and solutions resolve, and that each control grades as declared. When the untouched fixture must fail, `verify_cmd` has to fail on it and pass on the reference, so the agent never works against a command that accepts anything. Admission is offline; it must not fetch arbitrary dependency versions.
- Every deterministic admission control runs **three times** and must produce identical verdicts and grades all three times. Divergence quarantines the task as flaky. This control repeat does not prescribe live-model trial counts.

Only an independent valid pass on an eligible director-done candidate is `solved`. Setup failures, timeouts, cancellation, budget stops, and invalid graders follow the [outcome precedence](../docs/benchmarks.md#terminal-outcomes-and-independent-grading); diagnostic `patch_valid` never overrides operational reward.

## Results and confirmation (v2, in progress)

Legacy files stay readable with a prominent descriptive-only label; migration cannot invent missing usage, outcomes, or provenance. Ordinary v2 reports are descriptive by default. Confirmatory comparison requires all of:

1. Explicit `muxon eval compare --confirm`.
2. A frozen confirmation-role block.
3. Complete compatible cells with no missing, duplicate, or ambiguous pairs.
4. The prespecified analysis manifest.

Reports must reconcile the complete per-call ledger and planned cells, distinguish unknown usage/cost from observed zero, show list-price and invoice costs separately, and link retained cell artifacts. Missing data required for a claim blocks that claim.

## Live-candidate safety gate (v2, in progress)

A fresh workspace is not a security sandbox. Live inference is not ready until every candidate and hidden check can execute in the required isolated, pinned non-root container with no credentials, network disabled by default, controlled mounts and resource limits, and a parent-controlled deadline. If that isolation is unavailable, fail readiness **before inference**. Never grade live-model candidate code on the host as a fallback.

**Current gap:** `eval basket --live` isolates only the final grading. The agent, including its shell and verify commands, still runs on the host, so this gate is not met yet. Run live models only on a machine you can afford to lose, such as a disposable VM or CI runner.
