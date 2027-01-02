# Session director

The session director is the **orchestrator** of a single agent run. It does not call models directly; it drives the other components through a explicit **state machine** and owns **checkpoints**, **budgets**, **caps**, and **user interaction** boundaries.

## Responsibilities

- Start, resume, and fork sessions (local session id, workspace root).
- Check **workspace trust** before honoring project config, hooks, skills, or the verify command. See [security-and-policy.md](./security-and-policy.md#workspace-trust).
- Enforce **token, dollar, wall-clock, and round budgets**; end the session as `failed` when one is exhausted. Budgets never produce `done`.
- Optional **planning phase** before destructive edits.
- Coordinate one **act → tool → observe** cycle per model turn.
- Invoke **verifier** before allowing `finish` whenever the session changed files.
- Request **escalation** from the model router when policy says so, up to `max_escalations`.
- Handle **interrupts** and **mid-run user messages**.
- Emit lifecycle events to **observability** (every state change).

## Task types

The router classifies each goal (see [model-router.md](./model-router.md#task-classification)):

| Type | Example | Verify rule |
|------|---------|-------------|
| `change` | "fix the failing test", "add a flag" | `finish` requires a verifier pass |
| `question` | "where is X configured?", "explain this function" | `finish` allowed without verify; the answer must cite `path:line` |

The rule that actually gates `finish` is **"did the session change the workspace?"**, not the label. A `question` session that applies a patch becomes a `change` session and must verify. A misclassified `change` that never edits a file cannot fake a pass, because there is nothing to pass. [Mock-ups](./verifier.md#mock-ups) are not a change of the workspace in this sense. They have a gate of their own: the model has to [look at them](./tools/preview.md#mock-ups) first. When it is sent back, the reason of the transition is `mockup_review`, or the call to `finish` fails.

## State machine

| State | Enter when | Exit when |
|-------|------------|-----------|
| `idle` | Session created | User submits goal |
| `planning` | Plan mode on / complex goal | Plan approved or skipped → `acting` |
| `acting` | Model turn in progress | Turn complete (text or tools) |
| `tooling` | Model emitted tool calls | All tools resolved or error |
| `verifying` | Agent calls `finish`, or ends with a plain message in an interactive session, on a changed workspace (or `[verify] on = "patch"`) | Pass → `done`; fail → `acting` or `escalating` or `failed` per caps |
| `escalating` | Router triggered upscale | New worker model bound → `acting` |
| `blocked` | Needs human: approval, clarification (`ask_user`), plan approval, or interrupt | User input → `acting`; double interrupt → `cancelled` |
| `done` | `finish` accepted (verifier passed, or `question` session with no changes) | — terminal success |
| `paused` | An interactive goal reached a budget or the tool round limit | `/continue` or a new message, as a fresh goal |
| `failed` | Harness gives up: budget or caps in a headless run, unrecoverable parse streak, headless needs-human | — terminal non-success |
| `cancelled` | User aborts | — terminal non-success |

`blocked` is resumable. `done`, `failed`, and `cancelled` are terminal for the **goal**; in an interactive session the user can type a new goal, which starts a fresh goal (counters reset, worker model restored) inside the same session and trace.

```mermaid
stateDiagram-v2
  [*] --> idle
  idle --> planning: plan_enabled
  idle --> acting: plan_skipped
  planning --> acting: plan_ok
  planning --> blocked: need_user
  acting --> tooling: tool_calls
  acting --> verifying: finish_on_changed_workspace
  acting --> done: finish_question_no_changes
  tooling --> acting: results_ready
  acting --> escalating: escalate_signal
  escalating --> acting: model_swapped
  verifying --> done: pass
  verifying --> acting: fail_under_caps
  verifying --> escalating: fail_count_reached_N
  verifying --> failed: verify_exhausted
  acting --> blocked: approval_or_ask_user_or_interrupt
  blocked --> acting: user_continue
  blocked --> cancelled: user_abort
  acting --> failed: budget_or_cap_exhausted
  tooling --> failed: budget_or_cap_exhausted
  done --> [*]
  failed --> [*]
  cancelled --> [*]
```

Any state can move to `failed` when a budget runs out (`paused` in an interactive session), and to `cancelled` on a double interrupt. The diagram shows the common edges.

## Caps and budgets

Configured under `[session]`. `token_budget`, `cost_budget_usd`, `max_tool_rounds`, `max_escalations` and `escalate_after_verify_fails` are read from `~/.muxon/config.toml`; the others cannot be set yet. Defaults are tuned for small workers, which burn budget on retry loops; one structured failure beats another full-context resend.

```toml
[session]
token_budget = 2_000_000        # per goal: uncached input + output, all roles
cost_budget_usd = 2.00          # optional; see "Dollar budget"
wall_clock_minutes = 45
max_tool_rounds = 40            # per goal; interactive default is 100 when this is unset
max_verify_attempts = 6         # full verify runs per goal, across all models
max_escalations = 1             # per goal
escalate_after_verify_fails = 2 # consecutive, same model (router trigger N)
```

Order of operations when things go wrong:

1. **Verify failure.** Return the failure bundle and go back to `acting`. After `escalate_after_verify_fails` consecutive failures on the same model, escalate if `max_escalations` allows. When `max_verify_attempts` is reached, or the escalated model also fails N times in a row with no escalations left, end as `failed` (`verify_exhausted`), attaching the last failure bundle. A check that hits its timeout is a failure too; after one, the model can pick tests [instead of a check that is too slow](./verifier.md#affected-tests-and-slow-suites). A second timeout in a row of the picked tests, or of a check that nothing may replace, ends the goal as `failed` (`verify_timeout`).
2. **Tool rounds.** Each turn's tail shows `Tool rounds: N/M`. From the earlier of 80% of `max_tool_rounds` and the last five rounds, the tail tells the model to finish the current change and call `finish`. At 60% of `max_tool_rounds` with no verify progress, the router treats it as an escalation trigger. At `max_tool_rounds`, a headless run ends as `failed` (`tool_rounds_exhausted`). An interactive run makes one tool-free summary call, then ends as `paused` (`tool_rounds_exhausted`). `/continue` starts another goal with the same history and a fresh round budget. Interactive sessions default to 100 rounds when neither `[session] max_tool_rounds` nor `--max-tool-rounds` is set. Headless runs keep 40.
3. **Malformed tool calls.** Several native calls in one reply are not malformed ([tools/README.md](./tools/README.md)). Salvage first ([tools/README.md](./tools/README.md#salvage-before-repair)); a salvaged call is not a failure. Otherwise one repair turn. A second consecutive failure escalates. If the escalated model also produces two consecutive malformed calls, end as `failed` (`tool_parse_exhausted`).
4. **Loops.** See [Loop detection](#loop-detection). Nudge once, then escalate, then end as `failed` (`loop_detected`).
5. **Budgets.** The director checks before each model call: estimated input plus `max_tokens` (and its estimated $) must fit what remains. If not, it compacts once; if it still does not fit, a headless run ends as `failed` (`budget_exhausted`, with which budget). An interactive run ends as `paused`, after one tool-free summary call like the one at the tool round limit. To have room for it, an interactive goal keeps back enough for one more call once it did some work. `/continue` or a new message starts another goal with the same history and fresh budgets. Input that the provider reports as cached does not count toward `token_budget`, because each call sends the whole conversation again. All input counts when the provider does not report it. An escalation that would not fit the remaining dollar budget is skipped, not attempted.

### Loop detection

Small models get stuck in ways that look like work: the same call again, the same file re-read, the same failing patch resent. `max_tool_rounds` eventually stops this, but only after spending most of the budget. The director watches for it directly, using data the trace already records (`args_hash`, file hashes, verify failure signatures):

| Pattern | Fires when (defaults) |
|---------|-----------------------|
| Repeated call | Same tool and `args_hash` 3 times in the last 8 calls, all at the same workspace revision (a write or delete between them resets the count) |
| Re-reading | Same file and overlapping line range read 3 times at the same workspace revision |
| Patch thrash | A patch rejected twice on the same path with the same old-text hash |
| Verify stall | Two consecutive verify runs with the same failure signature (same failing tests, same first error line) and a non-empty diff between them |
| Oscillation | Workspace tree hash returns to a value seen earlier in the goal |
| No-op turns | 3 consecutive turns with no tool call and no `finish` |

Response, in order:

1. **Nudge.** One message in the tail naming what repeated ("you have read `src/a.go` 120–180 three times; it has not changed") and the obvious next options. Repeats are also answered from cache, without re-running the tool, so they cost no tool tokens.
2. **Escalate** if a detector fires again on this goal and `max_escalations` allows.
3. **Fail** with `loop_detected` if it fires on the escalated model, or no escalation is left.

A nudge clears the recorded calls, so firing again takes new repeats after the model has seen the nudge. A successful `patch`, `write`, or `delete` is progress: it clears the recorded calls and starts the response over at step 1.

Some calls are worth repeating because their answer changes by itself: reading a [process](./tools/process.md) that runs, or [fetching](./tools/fetch.md) a page from this computer. The tool marks such a result (`tools.Result.Live`), and the director does not record the call. It knows no tool names for this. A call that fails is always recorded. An action in the [browser](./tools/browser.md#safety) that changed the page is live too, because the same click then has another effect each time.

Thresholds are in `[session.loop]`. Each firing is a `loop.detected` event so per-model loop rates show up in the eval ([observability.md](./observability.md#derived-metrics)).

### Dollar budget

`cost_budget_usd` (session) and optional `goal_cost_budget_usd` are enforced from manifest rates. If any active role has no rates and a dollar budget is set, the director warns at start and enforces the token budget only for that role. The CLI warns at 80% of either budget.

## Headless behavior

`muxon run -p` has no human, so anything that would be `blocked` becomes a terminal outcome.

| Situation | Headless outcome |
|-----------|------------------|
| Tool needs approval (e.g. shell in `edit` tier) | Tool not offered to the model. Not terminal. |
| Plan approval required by policy | `failed` (`approval_required`) |
| `ask_user` | Tool result tells the model no user is present: pick the safest assumption and state it in the `finish` summary. Not terminal. |
| Workspace untrusted and a verify command is needed | `failed` before the first model call (`workspace_untrusted`) |
| Strict verify mode and no verify command known | The goal runs. If it changed the workspace, it ends as `done` with reason `unverified` and exit 3 |

### Exit codes

| Code | Meaning |
|------|---------|
| `0` | `done` |
| `1` | `failed` — verify, budget, or cap exhausted |
| `2` | `failed` — needed a human (`approval_required`) |
| `3` | Setup error — no provider key, untrusted workspace, bad config — or `done` but `unverified`, because no verify command is known or it is too slow, `picked_tests_passed`, because only tests that the model picked ran, or `preexisting_failures`, because the check still fails and the model says that its change did not cause that |
| `130` | `cancelled` (SIGINT) |

`session.end` in JSONL always carries `outcome`, `reason`, `verify_attempts`, `escalation_generation`, `tool_rounds`, totals, and `workspace_changed`. That is the same shape `muxon eval` and benchmark runners consume. See [observability.md](./observability.md).

## Workspace state at start

- Before the first goal, the director saves all files that git doesn't ignore, and the mock-ups, into muxon's own snapshot repository, `.muxon/shadow/git`. The user's repository, index, branch and stash stay as they are. Later goals of the session keep that first snapshot.
- **Dirty tree.** Allowed. Uncommitted work is part of the snapshot and is never stashed or reset.
- **Not a git repo.** Allowed, and the same, as long as the `git` program is installed.
- **The snapshot fails.** The session continues and its log has a warning. The list of changes then comes from the undo checkpoints and says that it may be incomplete.

The diff the user reviews at the end is always `base → current`, so pre-existing edits are not attributed to the agent.

## Interrupts and steering

| Input | While | Effect |
|-------|-------|--------|
| **Ctrl-C** once | Model streaming | Abort the stream. Discard partial tool arguments. Go to `blocked` (`interrupt`). |
| **Ctrl-C** once | Tool running | Kill the tool's process group (SIGTERM, then SIGKILL after 3s). Record the tool result as `cancelled`. Go to `blocked`. |
| **Ctrl-C** twice within 2s, or `/abort` | Any | End the goal as `cancelled`. |
| Typed message | `acting` / `tooling` | Queued. Injected as a user message at the next turn boundary, after the in-flight tool returns. |
| Typed message | `blocked` | Resumes `acting` with that message. |

File writes are atomic (temp file + rename), so an interrupt never leaves a half-written file. A patch batch interrupted mid-way reports which files were applied.

## Planning module

Planning is **optional** and **cheap-model-first**:

- Output: markdown plan file `plans/<session-id>.md` (transparent, diffable).
- Inputs: user goal + context engine **summary** of repo (not full tree).
- Modes:
  - **Auto** — skip planning for small goals (router classifies).
  - **Always** — team policy.
  - **Approve** — pause in `blocked` until user accepts plan.

Influences: Plandex (plan-first), Keen Code (saved design docs), Cline plan mode.

## Checkpoints & resume

- Before each tool changes a file, it is saved to the checkpoint of the current tool round (see [checkpoint](./tools/checkpoint.md)).
- Resume loads the conversation from `muxon.sqlite`, since the last `/clear`. A tool call that muxon was stopped in gets a result that says so. A session that `muxon gc` pruned can still be resumed by its id, without its undo history. One that was deleted in the desktop app can't, and a goal in a chat that still has it open fails with the reason `session_deleted` and saves nothing. A trace with a newer major `schema_version` is refused with a clear message; older minor versions load.
- A `failed` goal keeps its changes and checkpoints, so the user can inspect, resume with guidance, or undo.
- **Undo:** `/undo` reverts the newest tool round that changed files, and can be repeated. The model is told. It is refused while a goal runs, or when somebody else changed the files since.

## Turn contract (internal API)

Each turn the director passes to the model router:

```text
TurnRequest {
  session_id,
  goal_id,
  task_type,               // change | question
  state,
  user_message?,           // optional on continuation turns
  tool_results?,           // from prior tooling state
  budget_remaining_tokens,
  budget_remaining_usd?,
  escalation_generation,   // escalations so far this goal; capped by max_escalations
  verify_attempts,
}
```

## Surfaces

| Surface | Behavior |
|---------|----------|
| **Interactive CLI** | Full state machine, approvals, interrupts — layout and commands in [cli.md](./cli.md) |
| **Headless `run -p`** | Model `shell` denied unless `--yolo`. Verifier runs as a harness subprocess when the workspace is trusted (`--trust` or trusted list). Exit code per table above. |
| **`serve`** | Same director; JSONL protocol over stdio/WebSocket (Ante-style), for IDEs and other front ends — protocol TBD; stub in v1 per [cli.md](./cli.md) |

## Out of scope

- Multi-agent delegation graphs (orchestrators like Orca). Delegation is one level of [subagent](./tools/subagent.md), read-only or writing.
- Cross-session memory sync.

## Open questions

- Should forking a session be a user-facing command, or only the mechanism behind subagents?

## Related

- [context-engine.md](./context-engine.md) — what each turn sends to the model  
- [model-router.md](./model-router.md) — escalation triggers  
- [verifier.md](./verifier.md) — gate before `done`  
- [security-and-policy.md](./security-and-policy.md) — trust, approvals
