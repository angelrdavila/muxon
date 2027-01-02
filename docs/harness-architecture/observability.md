# Observability

Observability makes the harness **debuggable**, **cost-transparent**, and **regression-testable** without storing prompt bodies on a server.

## Goals

- **Local-first JSONL trace** per session (replay, support, eval).
- **Per-turn metrics**: input/output/cached/reasoning tokens, USD estimate (when rates exist in manifest), model role, provider id, latency.
- **Harness-quality metrics** per model: tool-call parse failures, model calls per tool, edit apply strategy, cache hit rate. These are what tell us whether a capability profile is tuned right.
- **Eval hooks** for benchmark basket (see [research](../research/02-harness-landscape.md#12-suggested-eval-basket-prove-harness)).

## Trace storage

- Path: `.muxon/sessions/<session-id>/trace.jsonl` (gitignored by default).
- Verify logs: `.muxon/sessions/<session-id>/verify-<n>.log`, redacted, referenced by path from `verify.run`.
- Chat history: `$MUXON_HOME/muxon.sqlite` (default `~/.muxon/muxon.sqlite`), one SQLite database for every workspace on the machine. It holds messages, model calls with the context sent, tool calls, logs, and the list of [documents](./documents.md), with secrets redacted, and only the owner can read it (on Windows, it takes the permissions of the folder). Of a web address in a failed tool call, the logs have only the [site](./security-and-policy.md#site-approval). It runs in WAL mode, so several muxon processes can write at once; `MUXON_HOME` must be on a local disk, not a network share. Earlier versions wrote `.muxon/muxon.sqlite` in each workspace; muxon leaves those files alone and does not read them.
- **No remote upload** in ZDR mode.
- Optional export: user runs `muxon export-trace` for bug reports (redact secrets).

### Versioning

Every trace starts with `session.start` carrying `schema_version` (semver) and the `muxon` version. Minor versions only add fields; readers ignore unknown fields. Resume and replay refuse a newer **major** version with a message naming the version needed. Checkpoints carry the same field.

## Event types

| Event | Fields |
|-------|--------|
| `session.start` | schema_version, muxon_version, workspace, profile, permission tier, trusted, base_ref, dirty |
| `goal.start` | goal_id, task_type, router_confidence |
| `state.transition` | from, to, reason |
| `model.request` | role, provider_id, api, model_id, tool_protocol, structured_output, prompt_variant, served_context, estimated_input_tokens, prefix_hash (no body in strict ZDR export) |
| `model.response` | usage (input, cached, cache_write, output, reasoning), usage_estimated, truncated_by_server, finish_reason, cost_usd, provider_cost_usd, latency_ms |
| `model.call` | one attempt of a model call: role, call_id, attempt, model_id, served_model, outcome, error, usage, cost_usd, cost_known, context_window (only for calls that carry the conversation) |
| `tool.call` | name, round, arguments (evals only), args_hash, phase, parse_ok, constrained, salvaged, salvage_step, repair_attempt |
| `profile.downgrade` | field (`tool_protocol`, `structured_output`, `reasoning_history`, `served_context`), from, to, cause |
| `vision.off` | model_id. A goal came with pictures of the user, but the model is not known to see any. |
| `vision.refused` | model_id. The server takes no pictures, and the model gets none for the rest of the session. |
| `loop.detected` | pattern, count, response (`nudge`, `escalate`, `fail`) |
| `tool.result` | name, round, output (evals only), ok, truncated, duration_ms, apply_strategy (patch), trust, cancelled |
| `approval` | tool, decision, reason (policy, taint, trust) |
| `verify.run` | kind (full, lint, test), command, exit_code, passed, duration_ms, failure_count, tests_run, log_path |
| `test.record` | ok, error. Whether the company's muxon-server stored the result of the check. Only with a muxon-server. |
| `skill.skipped` | error. A [skill](./tools/skills.md) that is not offered, and why. |
| `secrets.skipped` | error. [Secrets of the user](./secret-store.md) that the keychain did not give, so that the goal can't use or hide them, and why. |
| `design.skipped` | error. The settings name a [design file](./context-engine.md#design-file) that can't be used, and why. |
| `compact.run` | level, tokens_before, tokens_after |
| `escalate` | from_model, to_model, reason, escalation_generation |
| `interrupt` | during (stream, tool), action (pause, cancel) |
| `session.end` | outcome (`done`, `failed`, `paused`, `cancelled`), reason, state, detail (evals only), verified, verify_attempts, escalation_generation, tool_rounds, workspace_changed, protected_files_changed, total_cost_usd, total_tokens |

An interactive session with several goals emits `goal.end` (same fields) per goal; `session.end` repeats the last goal's outcome plus session totals. A headless run has one goal.

`reason` on `session.end` is one of: `verified`, `unverified` (no verify command ran: the user chose that, or a headless run knew none), `answered`, `preexisting_failures` (the check still fails, and [the model says that its change did not cause that](./verifier.md#failures-that-the-change-did-not-cause)), `only_mockups` (the goal changed nothing but [mock-ups](./verifier.md#mock-ups)), `verify_exhausted`, `tool_rounds_exhausted`, `tool_parse_exhausted`, `loop_detected`, `budget_exhausted` (with `budget`: tokens, usd, wall_clock), `approval_required`, `user_cancel`, `workspace_untrusted`, `no_verify_command`.

Strict ZDR profile: omit message bodies from events; keep hashes and sizes only.  
Dev profile: optional full prompt logging locally (required for trace replay fixtures).

## Derived metrics

| Metric | From | Why |
|--------|------|-----|
| `cache_hit_rate` | cached / input tokens | Detects prefix instability; `prefix_hash` changes within a model binding are a bug |
| `model_calls_per_tool` | model.request vs tool.call | Cost of `two_step` on this model |
| `malformed_call_rate` | tool.call.parse_ok | Whether the profile's `tool_protocol` fits the model |
| `salvage_rate` | tool.call.salvaged | High means the protocol or `text_tool_dialect` is wrong, even if calls succeed |
| `loop_rate` | loop.detected per goal | How often the model gets stuck; compare across models and prompt variants |
| `truncation_rate` | model.response.truncated_by_server | Server is honoring less context than the profile claims |
| `percent_well_formed` | patch apply_strategy ∈ {exact, whitespace} | Edit-format fit; fuzzy applies counted separately |
| `cost_per_done` | session.end | Product metric |

## CLI cost report

Commands:

- `muxon cost` — session totals  
- `muxon cost --last` — last task block  

Display example:

```text
Session: 4.2M in (3.1M cached) / 180k out (40k reasoning)  ~$1.14  (worker 92%, escalated 8%)
```

## Eval integration

- `muxon eval run task.json` copies the fixture into a fresh temp workspace, runs the director, then runs the task's hidden `check` (files copied in only after the agent exits). Reward is 1 only when that check exits 0. A timeout is reward 0 with `timeout_hit`.
- `muxon eval basket --matrix evals/matrices/default.yaml --trials 3` writes `.muxon/eval/runs/<run-id>/results.jsonl` and `run.json`. `--budget-usd` counts the cost of every call in the run; at the cap no new call starts.
- Eval trials turn on `TraceToolDetails`, which adds tool arguments, tool output and the stop detail to the trace, redacted and clipped to 4 KB each. User sessions leave it off. `model.call` carries `cost_usd` when the price is known.
- Each trial also gets `calls.jsonl`: the messages new since the previous call, tools, reasoning, reply, tokens, time and error of every model call, redacted and written as the call ends. `muxdev evals show` prints it.
- `muxdev evals check` runs the [small checks](../../evals/README.md#small-checks): frozen tool calls go through the normal session loop, then the model gets a few turns.
- `muxdev` saves runs in `~/.muxon/eval`. `muxdev evals compare` pairs identical tasks and prints an exact permutation p-value.
- `eval basket` and `muxdev evals run` end with a report that groups failures by cause, saved as `report.txt`. `--area` limits a run to tasks with that [area](../../evals/README.md#areas).
- `muxon eval report <run-id>` groups by model and capability overrides and prints a task-clustered 95% bootstrap interval. `muxon eval compare <run-a> <run-b>` pairs tasks and prints an exact McNemar p-value.
- `muxon run --eval tasks/muxon-session-gc.json` still appends one row to the workspace `.muxon/eval/results.jsonl` from `session.end`. That path is not the hidden grader.
- Weekly workflow (`.github/workflows/eval.yml`) runs the DeepInfra slice. The frontier row is manual. A harness change that helps the frontier row while hurting the 9B row is a regression.
- How those rows become a score, and how SWE-bench gets graded outside this binary: [benchmarks.md](../benchmarks.md).

Trace schema subset aligned with opencode-harness ideas (compatibility optional).

## When the window stops responding

The desktop app writes its log and Go crashes to `$MUXON_HOME/desktop.log`. A new one starts with the app, and the last one stays as `desktop.previous.log`. `desktop/internal/watchdog` adds what neither shows: what the app was doing while its window was frozen.

- It asks the main thread for an answer once a second. That thread handles the input and draws the window.
- After 2 seconds without an answer, it writes the stacks of all goroutines to `$MUXON_HOME/desktop-freeze-<UTC time>.txt`, and once more after 10. Two files with the same stack point to a deadlock, and two that differ to slow work. The log gets the path, and how long the freeze was if it ends.
- After a file, freezes shorter than 10 seconds are only in the log for a minute. The newest 10 files stay.
- Time in which the watchdog did not run either doesn't count, such as sleep. Neither does the start, until the first answer. A minimized window, a native dialog, and moving or resizing the window still answer. In rare cases on Windows, a question that arrives together with a file dialog waits until that closes. Goroutine 1 then shows the dialog.
- A file holds function names, places in the source, and the addresses or plain numbers that functions got. It has no text from the app. Nothing is uploaded.

It can't look into native code. A freeze in the system or the graphics driver shows only as goroutine 1 in a system call or a cgo call, with the Go function that made it. Nor does it notice a window that no longer draws while its thread still answers.

## Trace replay (harness self-tests)

Dev-profile traces double as **golden fixtures** for deterministic loop tests:

- A `replay` provider serves recorded `model.response` bodies in order. Each request is matched by sequence number and the hash of its assembled messages.
- A hash mismatch fails the test and prints the prompt diff. That catches unintended prompt-layout and cache-prefix changes, not just behavior changes.
- Tests assert the sequence of state transitions, tool calls, and the `session.end` outcome. Tool side effects run against a fixture repo in `testdata/`.
- `muxon trace record` captures a fixture; `muxon trace replay` re-runs one. Fixtures are re-recorded deliberately when the prompt layout changes on purpose.

See [tech-stack.md](./tech-stack.md#testing-lint-ci).

## Influences

- opencode-harness JSONL traces, MartinLoop signed receipts, Agent AFK `trace show`, Claudescope analytics (read-only across agents).

## Related

- [session-director.md](./session-director.md)  
- [model-router.md](./model-router.md)  
- [security-and-policy.md](./security-and-policy.md) — redaction
