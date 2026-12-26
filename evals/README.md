# Evals

Local coding tasks for `muxon eval`. The runner lives in [`harness/internal/eval`](../harness/internal/eval).

**Status:** Trustworthy-eval v2 is **implementation in progress**. Current tasks, commands, and result files are exploratory **LEGACY — descriptive only**. The [v2 contract](../docs/benchmarks.md#trustworthy-eval-v2-contract-implementation-in-progress) below and in the benchmark guide is implemented intent, not a claim of current CLI support; see [PROGRESS.txt](../PROGRESS.txt).

| Path | Contents |
|------|----------|
| `tasks/*.json` | One task per file: prompt, fixture, hidden check, timeout, tags |
| `checks/<task-id>/` | Hidden grader files, copied into the workspace only after the agent exits |
| `fixtures/<name>/` | Mini repos each task starts from |
| `matrices/*.yaml` | Model matrices for `eval basket` (`default`, `ci`, `opencode`) |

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

## Add a legacy task

1. Add a fixture under `fixtures/<name>/`, or reuse one.
2. Add `checks/<task-id>/` with the hidden test or script.
3. Add `tasks/<name>.json`. `fixture` and `check.files` resolve relative to `tasks/`, so use `"fixture": "<name>"` and `"files": "checks/<task-id>"`.

`fixtures/go-failing-test` is a copy of `harness/testdata/fixtures/go-failing-test`, which the Go unit tests use. Edit them separately.

## v2 task and admission contract (in progress)

The following are requirements being implemented, not current command support:

- Task and result records carry repository/cluster and stratum explicitly. Stable cell identity includes block, arm, task, and replicate, with schedule index and time block recorded separately.
- Each task declares `change_required`, `already_fixed`, or a named integrity control and its expected base, no-op, reference, and wrong-answer behavior. Change-required tasks reject no-op; already-fixed controls may pass no-op as declared; named integrity controls use their explicit expectation.
- Reference solutions live outside agent-accessible fixtures and hidden-check copy roots. Public tasks are development data, not a private holdout or a real-work headline.
- The planned `muxon eval validate` checks schema, fixture/check/verification resolution, and the declared control expectations. Admission is offline; it must not fetch arbitrary dependency versions.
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
