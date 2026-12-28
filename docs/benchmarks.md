# Benchmarks

How coding-harness scores are actually produced, and how muxon can report them from this repo.

A published score is a **harness–model pair** on a **pinned dataset**, graded by a program that runs after the agent exits. The model does not grade itself. The harness does not get to decide that a task passed. Holding the model fixed and swapping the harness moves the score, sometimes by more than swapping a nearby model. That is the measurement this product needs.

## What gets scored

Every serious bench has the same four pieces.

| Piece | Role |
|-------|------|
| Task | A repo or container, plus a natural-language instruction |
| Agent run | The harness and one pinned model, until it exits or the timeout fires |
| Hidden check | Tests the agent did not write, run after the agent process is gone |
| Aggregate | Passed tasks divided by tasks attempted, plus cost and time |

A task with 9 of 10 tests passing scores **0**. Partial credit exists inside some graders and is not the headline number.

Timeouts, crashes, empty patches, and harness exceptions count as failures in a fair report. Dropping them and dividing only by the tasks that “finished cleanly” inflates the rate.

## SWE-bench

[SWE-bench](https://www.swebench.com/) turns a real GitHub issue into a patch task. The canonical sets:

| Set | Size | What it is |
|-----|------|------------|
| Full | 2,294 | The original test split |
| Lite | 300 | A smaller slice used for iteration |
| Verified | 500 | Human-filtered instances (OpenAI, 2024) |

The agent sees the issue text and the repo at the base commit. It emits a unified diff. It does not see the tests that were added in the fixing pull request.

Grading is a separate Python harness, usually Docker, one container per instance ([evaluation guide](https://www.swebench.com/SWE-bench/guides/evaluation/)):

1. Start from the base commit.
2. Apply the model patch with `git apply` / `patch`. If it does not apply, the instance errors and is not resolved.
3. Apply the official `test_patch` (the hidden tests).
4. Run two lists recorded from the original PR:
   - **FAIL_TO_PASS** — tests that failed before the gold fix and passed after.
   - **PASS_TO_PASS** — tests that passed before and after, so the patch must not break them.
5. `f2p` is the fraction of FAIL_TO_PASS tests that pass. `p2p` is the fraction of PASS_TO_PASS tests that pass.

The grader’s status function is explicit (`swebench/harness/grading.py`):

- **FULL** when `f2p == 1` and `p2p == 1`. This is the only status that counts as resolved.
- **PARTIAL** when some but not all FAIL_TO_PASS tests pass and every PASS_TO_PASS test passes. Leaderboards do not give this credit.
- **NO** otherwise.

**Resolution rate** = instances resolved / instances submitted. An empty patch is submitted and unresolved. An instance that never produced a `report.json` (container failed, patch did not apply, timeout) is an error, not a quiet omission. The FAQ counts those separately from “unresolved,” and a honest report shows both. Reusing a `run_id` for the same `instance_id` returns the cached grade even if the diff changed. A new diff needs a new `run_id`.

Two known holes in the number:

- The executed tests are the tests touched by the original PR, not the repo’s full suite. A patch can be marked resolved and still fail tests that were never run ([SWE-bench #280](https://github.com/swe-bench/SWE-bench/issues/280)).
- A model patch that creates a file the hidden `test_patch` also creates can poison the grade. Upstream has patched this ([SWE-bench #538](https://github.com/swe-bench/SWE-bench/issues/538)); a local harness and the hosted `sb-cli` have disagreed. Use a current grader.

Verified is the set people quote. It is also contaminated by now, and some instances have brittle tests (a Django loader bug zeroed correct fixes). Treat Verified as a comparison set with the grader version pinned, not as a clean measure of “can this model code.”

The prediction file muxon would emit is JSONL, one object per task:

```json
{"instance_id": "sympy__sympy-20590", "model_name_or_path": "muxon+Qwen/Qwen3-Coder", "model_patch": "diff --git a/..."}
```

## What changes when the harness changes

Most leaderboards vary the model and leave the agent unstated. The useful experiment for muxon is the opposite.

Ante ran one model (`deepseek/deepseek-v4-flash-0731`), the same ten Terminal-Bench 2.1 tasks, one trial, and the same Daytona sandbox through Ante, Ante with a short prompt, Pi 0.73.1, OpenCode 1.18.4, and Hermes ([How much does the agent harness matter?](https://antigma.ai/blog/2026/08/04/harness-matter), 4 Aug 2026). Pass counts were 10, 9, 7, 7, and 7. They priced every harness on one token table so a provider’s markup would not look like a harness cost. On that table, Pi’s invoice was about ten times the reference price of the same tokens. OpenCode’s reported cost missed reasoning tokens. Ten tasks move ten points when one task flips, so Ante correctly calls this a probe, not a ranking.

A later write-up ran GLM-5.2 through four harnesses on all 89 tasks, five trials, and reported a 13 point gap between the best and worst harness on that model ([kimchi.dev](https://kimchi.dev/blog/same-model-different-harness-terminal-bench)).

The scaffold-effect paper measured three harnesses, two models, and 50 Terminal-Bench Pro tasks (300 trials). Pass-rate gaps stayed inside 0–8 points. Tokens per solved task differed by about 40×. The Terminal-Bench paper’s own Claude Opus 4.5 pair was 52.1% on one harness and 57.8% on another, at 256.9M versus 3.9M input tokens ([paper PDF](https://kdd-eval-workshop.github.io/agenticai-evaluation-kdd2026/assets/papers/74_The_Scaffold_Effect_in_Codi.pdf)). A small accuracy gain can hide a large bill. muxon’s report has to show both.

## Can this live in the repo?

Yes. The grader stays a separate program. The repo owns the runner, the adapter, and the report. The Go CLI does not reimplement pytest or Docker.

## Trustworthy eval v2 contract (implementation in progress)

**Status:** This section is the implemented-intent contract for eval hardening E0–E7, not a claim that the current runner or CLI satisfies it. Existing result files and scores are exploratory **LEGACY — descriptive only**. See [PROGRESS.txt](../PROGRESS.txt) for current gate status.

### Blocks, arms, and cells

- The result schema is explicitly versioned; readers reject unknown or outdated versions instead of guessing at missing semantics.
- Every planned cell records stable experimental-block, arm, task, and replicate identity, plus `schedule_index` and `time_block`. Both `Task` and `ResultRow` carry `repository`/`cluster` and `stratum`; clustered analysis must not depend on path conventions.
- Before execution, the experimental-block manifest fixes unique arm IDs, each exact arm configuration, the shared task/replicate assignment, scheduling policy, and cross-run compatibility. Every planned cell stays in the ledger; every attempted cell receives exactly one terminal result, including setup, provider, director, grading, and cancellation failures. A result-write failure invalidates the run explicitly.
- Arm labels are not pairing identity. Model, provider, harness, prompt, and tool settings describe an arm; they do not prevent cross-model or override comparisons. Pairing is by task and replicate within a compatible block with the same schedule and disjoint arms. Duplicate, ambiguous, missing, or coincidentally similar pairs are errors.
- Reports reconcile scheduled, attempted, valid-scored, invalid, cancelled, and unscheduled counts. Missing cells make a preregistered complete grid incomplete; they never disappear from the denominator.

### Terminal outcomes and independent grading

The terminal outcomes are `solved`, `unsolved`, `agent_limit`, `timeout`, `cancelled`, `provider_error`, `runtime_error`, `grader_invalid`, `budget_stopped`, and `not_run`. Director state/reason and grader error kind remain separate diagnostics. Apply this precedence in order:

1. A cell declined by scheduling is `not_run`. An assigned cell stopped by the run budget before starting is `budget_stopped` with `attempted=false`; exhaustion of a declared session/run budget after starting is also `budget_stopped`, with `attempted=true`. These outcomes receive reward zero and make a complete grid incomplete.
2. Parent cancellation at any point is `cancelled`. Do not start grading; cancel an in-flight grader through its parent context. Cancellation is never a grader failure.
3. Agent deadline exhaustion before an allowed terminal state is `timeout`, with reward zero. A later patch grade is diagnostic only and cannot change that reward.
4. Provider construction or authentication failure is `provider_error`. Manifest, workspace, tool, and unexpected director failures are `runtime_error`. Assigned failures remain operational non-solves in the assigned/operational denominator; only a separately labeled valid-observation sensitivity analysis may exclude them.
5. Director round/verification caps, parse exhaustion, loop detection, verification exhaustion, and other non-done terminal states map to `agent_limit` or `unsolved`, preserving the director reason. Reward remains zero even if diagnostic grading finds a passing patch.
6. Only director `StateDone` within declared caps is eligible for authoritative grading. A valid independent fail is `unsolved`; a valid independent pass is `solved` with reward one. Director `StateDone` alone never establishes a solve.
7. Grader start failure, crash, missing files, or grader deadline is `grader_invalid` with an explicit grader error kind such as `timeout`. It is not an agent timeout or ordinary `unsolved`; quarantine and regrade the complete affected block before confirmation.

Only `solved` earns reward one. Validity is separate from reward: an invalid grade is not an ordinary unsolved observation. `patch_valid` is a separate diagnostic for every independently graded candidate, including failed trajectories, and never overrides operational reward. Diagnostic grading may inspect a candidate after a failed trajectory only where the precedence above permits it; it cannot make that trajectory authoritative.

### Legacy results and confirmatory claims

Pre-contract files remain readable with a prominent **LEGACY — descriptive only** label. Migration must not invent missing usage, outcomes, or provenance. Ordinary v2 reports are also descriptive by default, and incomplete results remain clearly labeled debugging evidence.

A confirmatory comparison requires an explicit `muxon eval compare --confirm`, a frozen confirmation-role block, complete compatible cells, and the prespecified analysis manifest. Without all four, output is descriptive and cannot support a confirmatory ranking or non-inferiority claim. An ordinary complete development run does not become confirmatory automatically.

### Complete call and cost accounting

- The provider-adapter call ledger is the usage source of truth. Every HTTP attempt emits exactly one terminal record with call ID, cell identity (evals only), explicit role, request/response IDs, finish reason, error, usage presence, and cost presence. This includes both two-step calls, constraint and larger-output retries, repair, failed calls, streaming retries, and auxiliary routing, classification, compaction, and summarization calls.
- A stream closes its record only after the terminal usage-only chunk or documented stream end; an early finish reason cannot truncate usage. Aggregates reconcile exactly to the per-call ledger and every planned terminal cell. Failed work, retries, and auxiliary calls remain in totals and cost per solve; cost per solve is undefined with zero solves.
- Presence is tracked per metric. Observed zero differs from unknown input, output, cache, cache-write, reasoning, usage, or price data. Missing usage is never serialized as a real zero, and token categories are included without double counting. An explicitly configured free/local arm may record zero only by policy.
- Normalized list-price cost and provider invoice cost are retained and reported separately. Actual-spend enforcement uses the invoice when available, otherwise the list-price estimate, with conservative pre-call reservations and terminal reconciliation; it never silently substitutes one cost basis for the other.
- If a paid call's pre-call bound is unknowable, do not start it. If terminal usage or enforcement cost remains unknown, stop scheduling new paid cells and mark the run cost-incomplete. Unknown usage or cost required for a claim blocks that claim.

### Evidence, admission, and live-candidate isolation

- Retain each cell's trace, redacted verification/grader logs, original candidate diff, sanitized diff, terminal result, and call ledger after the temporary workspace is deleted. Run metadata includes content hashes, effective model/provider IDs and overrides, runtime caps, harness SHA and dirty-diff hash, toolchain and grader/container versions, artifact paths, cluster/stratum assignments, seeds, and analysis-code version. Missing or unreadable required artifacts fail completeness checks. API keys and secret environment values are never persisted; request/response body capture is an explicit local-development setting.
- Task metadata declares `change_required`, `already_fixed`, or a named integrity control, with expected base, no-op, reference, and wrong-answer behavior. `change_required` tasks reject no-op; already-fixed controls follow their declared passing behavior rather than a universal no-op-failure rule.
- Deterministic admission runs every declared control **three times** and requires identical verdicts and grades each time. Any divergence quarantines the task as flaky. This fixed control repeat does not prescribe live-model trial counts.
- A fresh process or workspace is not an OS security sandbox. Before live inference, the readiness check must prove that candidate execution and hidden checks will run in a pinned non-root container with no credentials, network disabled by default, a read-only base image, controlled writable/tmpfs mounts, CPU/memory/PID limits, process-group cleanup, and a parent-controlled deadline. Mount only the sanitized candidate and hidden evaluator inputs. If isolation is unavailable, fail before inference; never fall back to host execution of live-model candidate code. Container/grader infrastructure failure is `grader_invalid`.

Three layers, in the order they should be built.

### 1. A basket muxon grades itself

This subsection records the original exploratory runner and legacy rows. It matches the eval hook already sketched in [observability](./harness-architecture/observability.md); the v2 contract above governs hardening and confirmation.

A task file names a fixture repo, an instruction, and a verify command. `muxon eval` runs the session headless, then runs that command. Exit 0 writes reward 1. The agent does not see the verify command’s source and cannot write the result file.

Legacy rows in `.muxon/eval/results.jsonl` use fields including:

| Field | Why |
|-------|-----|
| `task_id`, `trial` | Identity |
| `reward` | 0 or 1, from the verify command |
| `model_id`, `provider`, `harness_sha` | The pair being measured |
| `input_tokens`, `output_tokens`, `cached_tokens` | Usage from the provider |
| `cost_usd` | Pinned list price in `models.yaml`, same table for every harness we compare |
| `wall_s`, `tool_rounds` | Speed and loop length |
| `escalations`, `malformed_tool_calls` | Whether the small-model protocol held |
| `salvaged_tool_calls`, `loops_detected` | Whether the model only worked because the harness caught its slips |
| `timeout_hit` | A timeout is a failure |

The basket is the set of tasks in [`evals/tasks`](../evals/README.md#tasks), held fixed: bugs from muxon itself, plus a root-cause hunt, a spec to implement, a refactor, a concurrency change and a feature in a long file. Run several trials. It is not a public leaderboard score.

Report, from those rows:

```text
pass_rate        = mean(reward)
cost_per_pass    = sum(cost_usd) / sum(reward)     # undefined if nothing passed
tokens_per_pass  = sum(input + output) / sum(reward)
seconds_per_task = mean(wall_s)
escalation_rate  = mean(escalations > 0)
malformed_rate   = sum(malformed_tool_calls) / sum(tool_rounds)
salvage_rate     = sum(salvaged_tool_calls) / sum(tool_rounds)
loop_rate        = mean(loops_detected > 0)
```

Run the basket across the model matrix in [observability](./harness-architecture/observability.md#eval-integration), smallest models included.

The task file is JSON. `check.files` is copied into the workspace only after the agent exits, and `check.cmd` is the grader. `verify_cmd` is still the command the agent is allowed to see.

```json
{"id":"muxon-session-gc-001","prompt":"`muxon gc` deletes the undo history of ...","fixture":"muxon-session-gc",
 "verify_cmd":["go","test","-count=1","./..."],
 "check":{"cmd":["go","test","-count=1","./..."],"files":"checks/muxon-session-gc-001"},
 "solution":"../solutions/muxon-session-gc-001.patch",
 "timeout_s":1200,"tags":["go","bug"]}
```

Commands:

```text
muxon eval basket --matrix evals/matrices/default.yaml --trials 3 --budget-usd 20
make eval
muxon eval report <run-id>
muxon eval compare <run-a> <run-b>
muxon eval export-swebench --instance repo__repo-1 --model muxon+qwen3-32b -o predictions.jsonl
```

Each run lives in `.muxon/eval/runs/<run-id>/` (`run.json` plus `results.jsonl`). Rows also carry `run_id`, `provider`, `harness_sha`, `manifest_hash`, `salvaged_tool_calls`, `timeout_hit`, `reason`, and `overrides`. Prices in `models.yaml` are pinned 2026-10-14 (DeepInfra Qwen3.5-9B and Qwen3-32B, OpenAI gpt-5). `evals/matrices/opencode.yaml` uses the OpenCode Go key: `OPENCODE_API_KEY`, or `~/.local/share/opencode/auth.json` under provider `opencode-go`. Its prices are the short-context rates from the OpenCode Go docs (Kimi K2.7 Code, GPT 6 Luna).

Legacy `muxon eval compare` output is descriptive, including its McNemar result. Under v2, development comparisons can diagnose a tool or harness flag, but only the explicit `--confirm` path and its frozen, complete inputs can support a confirmatory claim.

A frontier comparison must use the same tasks, a declared price table, complete accounting, and the confirmation policy above. A descriptive cost ratio is not a 3× claim, and a nonsignificant superiority test is not parity.

### 2. Public benches through their own graders

Do not re-grade SWE-bench inside Go.

**SWE-bench.** Headless muxon writes `predictions.jsonl`. Then:

```text
python -m swebench.harness.run_evaluation \
  --dataset_name princeton-nlp/SWE-bench_Lite \
  --predictions_path predictions.jsonl \
  --run_id <new id>
```

`muxon eval export-swebench` is the legacy export path. The v2 contract requires export from the evaluator-owned sanitized candidate, not `git diff HEAD` in the agent-mutated workspace, with new/deleted files and runtime-artifact exclusion covered by known-answer tests. Lite (300) is the iteration set. Verified (500) is what a public claim has to name, with the grader commit pinned. Full 2,294 is optional. Docker is required. A fresh `run_id` is required whenever the patch changes.

Traces stay on the machine. A published job lists task ids, rewards, token counts, and durations. Prompt and completion bodies stay in the local JSONL unless someone explicitly exports them.

## What a muxon report contains

A v2 report remains descriptive unless the confirmation requirements above are met. It contains:

- Dataset/version/hash, analysis role, block ID, exact arm configurations, harness SHA, and effective model/provider IDs.
- Unique tasks and replicates, scheduled/attempted/valid/invalid/cancelled/unscheduled counts, and the full outcome taxonomy.
- Per-trial rows and mean per-task single-attempt reward, not pass@k or majority-collapsed repeats. Pair repeated trials within task and use paired task/repository-cluster intervals; show all four McNemar cells for one binary outcome per independent task.
- Pass rate and interval alongside list-price and invoice cost, with unknown-versus-zero state. Cost per solve includes every planned call and is undefined with zero solves.
- Tokens, wall time, tool rounds, escalation, malformed/salvage, loop, truncation, and artifact links.
- Completeness, cost-completeness, artifact validation, and any legacy/incomplete descriptive-only label.

A 10-task probe can show that the harness moves the result. It cannot be placed next to an 89-task leaderboard row.

## Sources

- SWE-bench evaluation guide: https://www.swebench.com/SWE-bench/guides/evaluation/
- SWE-bench FAQ (resolution rate): https://www.swebench.com/SWE-bench/faq/
- Grader: https://github.com/SWE-bench/SWE-bench/blob/main/swebench/harness/grading.py
- SWE-bench paper: https://arxiv.org/abs/2310.06770
- SWE-bench Verified: https://openai.com/index/introducing-swe-bench-verified/
- Ante, harness held constant: https://antigma.ai/blog/2026/08/04/harness-matter
- Ante results page: https://antigma.ai/eval
- Scaffold effect (KDD 2026 workshop): https://kdd-eval-workshop.github.io/agenticai-evaluation-kdd2026/assets/papers/74_The_Scaffold_Effect_in_Codi.pdf
