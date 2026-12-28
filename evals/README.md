# Evals

Local coding tasks for `muxon eval`. The runner lives in [`harness/internal/eval`](../harness/internal/eval).

**Status:** Trustworthy-eval v2 is **implementation in progress**. Current tasks, commands, and result files are exploratory **LEGACY — descriptive only**. Parts of the [v2 contract](../docs/benchmarks.md#trustworthy-eval-v2-contract-implementation-in-progress) below and in the benchmark guide are not implemented yet; see [PROGRESS.txt](../PROGRESS.txt).

| Path | Contents |
|------|----------|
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

### Areas

`areas` in a task file says which part of muxon the task puts under load. It isn't the subject of the fixture: `muxon-session-gc-001` fixes a cleanup bug, but what it tests is whether the agent works from test results.

| Area | What it tests | Tasks |
|------|---------------|-------|
| `edit` | Many edits, or exact edits in long files | `muxon-patch-indent`, `muxon-udiff-hunks`, `muxon-stale-edit`, `py-templates` |
| `search` | Finding the right code across packages | `billing-statement`, `muxon-salvage-json`, `shop-money` |
| `planning` | Work with many steps, from a spec | `cron-schedule`, `loader-cache`, `py-templates`, `shop-money` |
| `verify` | Working from test results until the task is done | `cron-schedule`, `loader-cache`, `muxon-salvage-json`, `muxon-session-gc` |

The tags follow the tool use seen in one batch of a small model. Every task uses most tools, so an area is a focus, not an isolated test.

Each fixture has a doc that states the full behavior and a visible test that covers part of it. The agent sees that test fail and can work against it. The hidden check covers the rest of the doc, so passing the visible test isn't enough.

**Difficulty isn't measured with muxon yet.** In a trial outside muxon, a small hosted model working in a mature coding agent solved all ten in one attempt each, after being told that hidden tests cover the whole doc. So the tasks are solvable and the docs are clear enough, but a strong model may score close to 100%. They are most useful for weaker models and for comparing harness changes. After the first real baseline, harden or drop the tasks that every model solves.

## Run the exploratory basket

These commands use the legacy runner and do not opt into v2 confirmation. From the repo root:

```sh
make eval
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
go run ./harness/cmd/muxdev evals run --provider opencode --model opencode-go-kimi --tasks 'evals/tasks/muxon-*.json'
```

### Which runs to do

| When | Command (after `go run ./harness/cmd/muxdev`) |
|------|---------|
| After a fix to one area | `evals run --provider deepinfra --model qwen4-35b --area edit` |
| To see if a failure was noise | `evals rerun` (failed tasks of the latest run, twice each, same model) |
| Before a merge, or for a new model | `evals run --provider deepinfra --model qwen4-35b --trials 3` (all 30 runs) |

`evals rerun` and `evals report` also take run ids, or a directory that holds runs. A rerun's report shows each task's old and new results.

### Read the results

Every run ends with a report, also saved as `report.txt`, that groups the failures by cause. `evals report` prints it again for free. The cause is a rule applied to the trace, so read it as where to look first, not as proof.

Each trial has a directory under `.muxon/eval/runs/<run-id>/artifacts/`:

| File | Contents |
|------|----------|
| `trace.jsonl` | Every model call (tokens, cost, time) and tool call (arguments, output, time), then `session.end` with the reason, state and round where it stopped |
| `candidate.patch`, `original.patch` | What the model changed |
| `grader.log` | Output of the hidden check, if it ran |

Tool arguments and output are clipped to 4 KB each, and likely keys are removed. Only evals record them; normal muxon sessions don't.

- Keys come from `.env` or your shell: `ANTHROPIC_API_KEY`, `DEEPINFRA_API_KEY`, `OPENCODE_API_KEY`. A missing key stops the run before the first trial.
- Use `--task <id>` to run one task, and repeat it for more.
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
