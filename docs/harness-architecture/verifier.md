# Verifier

The verifier is the **quality gate** between “the model said it’s done” and **session `done`**. It encodes engineering reality: **green tests / lint** matter more than confident prose.

Verification is run **by the harness**, not by the model. The harness spawns the configured command as its own subprocess and hands the model a short, failure-focused result. This is what benchmarks and repair loops use, and it means the worker only needs reliable `read` / `patch` calls, not reliable shell use plus "I'm done" judgment. Model [`shell`](./tools/shell.md) is a separate, optional debug tool in the `full` tier; official pass/fail never depends on it.

## Responsibilities

- Run the configured **verify command** when the agent calls `finish` on a changed workspace (and optionally after patch batches). [Mock-ups](#mock-ups) don't count.
- Return structured **pass / fail** + a small failure bundle to the session director and model; keep full logs on disk.
- Flag **verify gaming** (edits to tests or verify config).
- Feed **failure signals** to the model router for escalation.
- Block `finish` until pass (or explicit user override).

## Mock-ups

A goal that changed only [mock-ups](./tools/preview.md#mock-ups), the files in `.muxon/mockups/`, ends without the check, because it changed nothing that the check covers. The model has to [review them](./tools/preview.md#mock-ups) instead. Its reason is `only_mockups`, or `answered` if it ended with a message. One more changed file, and the check runs as always.

What counts is where a file really is. A write through a link that leads out of the folder is a change of the project, and so is moving a file into the folder or out of it. If muxon can't tell what changed, the check runs.

## Trust

The verify command comes from the repo (`muxon.toml`, `package.json` scripts, `Makefile`). Running it executes repo code as the user, outside the model's permission tier. So verify execution is gated by **workspace trust**, not by tier:

- **Trusted workspace:** run the resolved command.
- **Untrusted, interactive:** show the resolved command once and ask. Approval is remembered per workspace until the command string changes.
- **Untrusted, headless:** setup error (`workspace_untrusted`, exit 3) unless `--trust`, a user-level `[verify] command`, or `--verify-cmd` is given.

See [security-and-policy.md](./security-and-policy.md#workspace-trust).

## Command resolution

Detection is a shortcut for a few common project files. It is not a list of what muxon supports: every other project works through steps 1 and 2, or through the question below. Don't add more project types to it.

Order (ADR-005):

1. CLI `--verify-cmd`
2. User or project `muxon.toml` → `[verify] command = "..."`
3. `package.json` with a `test` script → `npm test`, or the package manager that the project pins in `packageManager` or has a lockfile of. The placeholder script from `npm init` doesn't count.
4. `Makefile` → `make test` if target exists
5. Python → `pytest -q` if a config file mentions pytest
6. Go → `go test ./...`
7. Rust → `cargo test`
8. `package.json` with a `build` script → `npm run build`, with the same choice of package manager. A build is weaker than tests, so it comes last.

If nothing resolves:

- **strict** mode: the goal starts anyway, so questions work in any folder. When `finish` is called on a changed workspace, the harness detects again.
  - **Interactive:** it asks the model, once, to find the command in the project's own docs, CI config and build files and to pass it to `finish` as `verify_command`. The user sees the proposal and can run it, type another command, or finish without verifying (`unverified`, exit 0). The answer is kept for the session.
  - **Headless:** the goal ends as `done` with reason `unverified` and **exit 3**, so a script never takes unchecked work for checked work. A command that only the model proposed never runs without a user.
- A command is split into arguments without a shell. Quotes keep an argument together.
- `git diff --stat` is **not** a pass under strict. It is only an informational check under `manual` or `off`.

Always optional: `[verify] lint = "..."` (eslint, ruff, etc.).

## Subprocess policy

Verify is its own subprocess policy, not a special case of `shell`.

| Setting | Default | Notes |
|---------|---------|-------|
| `timeout` | 10 min | Per run, also for the `test` and `git` tools. `[verify] timeout = "20m"` overrides it. |
| `lint_timeout` | 2 min | For `[verify] lint`. |
| Environment | `CI=1`, `TERM=dumb`, no TTY, stdin closed | Stops watch modes and interactive prompts (jest/vitest watch, pagers). Provider API keys are scrubbed from the env. |
| Priority | Lower than normal | With a limit above 2 minutes, a check also waits while two long commands of other sessions run. The wait does not count toward `timeout`. See [sharing the computer](./tool-runtime.md#sharing-the-computer). |
| Kill | Whole process group; SIGTERM, SIGKILL after 5s | On timeout or interrupt. |
| Sandbox | Same as `shell` when enabled | See [security-and-policy.md](./security-and-policy.md#sandboxing). |
| Full log | `.muxon/sessions/<id>/verify-<n>.log` | Stdout + stderr, redacted with the trace redaction patterns. |

The verify timeout counts against the session wall-clock budget, so `max_verify_attempts × timeout` cannot silently turn into an hour.

## Cadence

```toml
[verify]
command = "pytest -q"
lint = "ruff check ."
on = "finish"            # finish | patch
filter_command = "pytest -q {filter}"   # enables the `test` tool
affected_command = "nx affected -t test --base={base}"   # runs instead of command
test_edits = "flag"      # allow | flag | approve | deny
test_files = ["qa/", "!src/test_mode.py"]   # adds to, or with "!" takes away from, what counts as a test
timeout = "10m"          # stop a check that hangs
```

- `on = "finish"` (default): full verify runs when the agent calls `finish` on a changed workspace.
- `on = "patch"`: full verify after each patch batch. Only sensible for fast suites.
- `lint`, when set, runs after every patch batch regardless. It is fast feedback, not the gate (except in `lint-only` mode).
- The model can run a **targeted subset** with the [`test`](./tools/test.md) tool between edits. Targeted runs never set the verified flag; only a full run does.

## Affected tests and slow suites

A full suite can be too slow to run for every change. Which tests a change affects is known only to the project's own tools, so muxon does not work it out. It uses the first of these that it can:

1. **The project's command for affected tests.** `[verify] affected_command`, or one that the model found in the project's docs, CI config or build files and passed to `finish` as `affected_command`. The user approves the model's command once per session. A goal that passes ends as `affected_tests_passed` with exit 0.
2. **The full check.** It ends as `verified`.
3. **Tests that the model picks**, once the check above hit its `timeout`. A goal that passes ends as `picked_tests_passed` with **exit 3**, and the user is told which tests ran and why.

`--verify-cmd` and `MUXON_VERIFY_CMD` replace `affected_command` too.

### Placeholders

| In `affected_command` | Stands for |
|-----------------------|------------|
| `{base}` | The commit that was checked out when the goal started. The files that differ from it include changes that are not committed. |
| `{files}` | The files that differ from that commit, also new ones, as paths from the workspace. The argument is repeated for each file: `--file={files}` becomes `--file=a --file=b`. Without git, the files that the goal changed. |

Neither is required. The full check runs instead when a placeholder could hide a change: there is no commit, a command changed files outside a repository, a file was deleted (`{files}` can't name it), or there are too many files for one command line.

### When the check is too slow

muxon can't tell a slow suite from a change that hangs. After the first timeout, the model can fix what hangs, and the same check runs once more. Or it picks tests: with `filter_command`, `finish` takes `tests`, one filter each, and the command runs once for each. Without it, `finish` takes `tests_command`, which needs the same approval as a [shell](./tools/shell.md) command, so a headless run can't use it and ends as `unverified`.

- All picked tests together have one `timeout`. If they hit it twice in a row, the goal ends as `failed` (`verify_timeout`).
- A changed file whose name marks it as a test has to be among the picks, by its path, its folder, or the name of a test in it. If it is not, they don't run and the model is told why. After three choices that can't run, the goal ends as `unverified`.
- No picked test also means `unverified`.
- muxon can't tell whether the picks cover the change, or whether a filter matched anything: some runners pass when nothing matches. So this is never `verified`, and CI should run the full check.

When other tests pass after a timeout, muxon remembers in `~/.muxon/slow-checks.json` that the check is too slow, for all worktrees of the project. The next goals ask for tests at once. It tries the full check again after a week, with a longer `timeout`, or when the command changes.

Evals set a check that nothing replaces. Only full checks are sent to a muxon-server as test records.

## Running the program

The verify command says whether the project's checks pass, not whether the program works: an app can build and still fail when it is opened. The harness does not try to find that out itself, because it would need to know how each kind of project starts.

The model does it, with the generic [shell](./tools/shell.md) and [process](./tools/process.md) tools. When both are offered, the system rules ask it to run what it changed before it finishes, to take the commands from the project (instructions such as `AGENTS.md`, the README, or the build files), and to say in its summary what it ran and what it could not check. When the [browser](./tools/browser.md) is offered too, they ask it to open the pages there and look at the errors that they report. They also name the operating system. This is guidance, not a gate. The gate is still the verify command.

To make the result dependable for one project, write how to run and check it in `AGENTS.md`, or put the check in a script and set it as `[verify] command`.

Processes that the model runs in the background are paused while verify runs ([process](./tools/process.md)). A page that is open in the browser stays open, and finds its server again afterwards.

## No check before the first edit

muxon doesn't run the verify command before the model starts. A full suite can take minutes, and the user would wait for it on every goal, even for a question. The check runs only after a change, and the model fixes what fails.

### Failures that the change did not cause

So muxon doesn't know which failures are older than the change. A project with a test that always fails must still not trap the model:

1. The check fails. The model sees the failures, and is told that muxon doesn't know how old they are.
2. It fixes what its change broke and what the goal asks for. If what is left has nothing to do with either, it calls `finish` with `preexisting_failures: true`.
3. The check runs again. If it shows no failure that the last check did not show, the goal ends as `done` with reason `preexisting_failures` and **exit 3**. Otherwise the model is shown the new lines and goes on.

This is what the model says, not something that muxon proved: a model can be wrong about a failure that it caused. So it never counts as `verified`, and every interface says that muxon did not check it. The flag counts only after a failed check in the same goal, so a model can't use it for failures that it has not seen. Without it, the check has to pass.

The comparison knows no framework. It compares the lines that look like failures, and those around them, without timings, line numbers, totals that don't count failures, and values with the form of something made up on every run: times, paths in the system's folder for temporary files, random ids and numbers with four or more digits that stand alone. A short number, or a number in a test's name, still counts as a difference. It can't tell, and does not accept the flag, when the output has no line that looks like a failure, when fewer tests passed than in the last check, when the exit code is higher, when a check timed out, or when the text changes from run to run in another way. A runner that crashes hides the tests after the crash, both times.

## Verify gaming

Strict verify invites passing by editing or deleting tests. A path counts as a test in any language when a directory or file name starts or ends with the word `test` or `tests`, or ends with `spec`: `foo_test.exs`, `FooTest.java`, `Foo.Tests/`, `user_spec.rb`. Go files need `_test.go`, as the Go tool does. `[verify] test_files` corrects this for a project. These are protected too:

```text
conftest.py jest.config.* vitest.config.* pytest.ini tox.ini .github/workflows/**
muxon.toml (the [verify] table)
```

| `test_edits` | Adding new test files | Modifying or deleting existing protected files |
|--------------|-----------------------|-----------------------------------------------|
| `allow` | allowed | allowed |
| `flag` (default) | allowed | allowed, recorded, shown in the `finish` summary and `session.end.protected_files_changed` |
| `approve` | allowed | needs user approval (headless: denied) |
| `deny` | allowed | denied |

Editing the `[verify]` table itself always needs approval (headless: denied). Benchmark runners should use `deny`.

## Verify flow

```mermaid
flowchart TD
  A[Agent calls finish on changed workspace] --> B[Harness runs verify subprocess]
  B --> C{pass?}
  C -->|yes| D[Set verified flag]
  D --> E[Accept finish -> done]
  C -->|no| F[Failure bundle to model; full log to disk]
  F --> H{attempts / fail streak vs caps}
  H -->|under caps| G[acting]
  H -->|fail streak >= N and escalations left| I[Router escalate]
  H -->|exhausted| J[failed: verify_exhausted]
```

Caps are owned by the [session director](./session-director.md#caps-and-budgets).

## Failure bundle (to model)

The model gets a small, failure-focused bundle, not a blind tail. Aider-style: roughly the first 50 lines of failing tests, assertions, and `file:line` hints.

```text
verify_result {
  passed: false,
  command: "npm test",
  exit_code: 1,
  duration_ms: 48210,
  failures: [
    { test: "parses empty input", location: "src/foo.test.ts:42", message: "expected [] got null" }
  ],
  excerpt: "... up to model_max_lines / model_max_bytes of the most relevant output ...",
  log_path: ".muxon/sessions/<id>/verify-3.log"
}
```

| Setting | Default |
|---------|---------|
| `model_max_lines` | 50 |
| `model_max_bytes` | 4 KiB |

**Built today:** the end of the output, plus up to 10 lines from the part that was cut that look like failures (`fail`, `error`, `panic`, `exception`, `assert`, `✕`, …). This is the same for every tool. A parser for one framework may add detail later, but nothing may depend on it.

The failure signature (failing test ids, or the first error line when there are none) is recorded so the director can detect a verify stall ([session-director.md](./session-director.md#loop-detection)).

`verify.run` in JSONL records command, exit code, duration, log path, and failure count — not the log body in strict ZDR export.

## Modes

| Mode | What `done` requires |
|------|----------------------|
| **strict** (default) | Full verify command exit 0. Or a [narrower check](#affected-tests-and-slow-suites), which has its own reason. Or only failures that [the model says it did not cause](#failures-that-the-change-did-not-cause), which ends as `preexisting_failures`, not `verified` |
| **lint-only** | Lint command exit 0 |
| **manual** | User types `/verify` or approves the diff |
| **off** | Nothing. `session.end.verified = false`. Dangerous; CI-only use |

`question` sessions that did not change the workspace finish without verify in every mode. See [session-director.md](./session-director.md#task-types).

## Relationship to `finish`

- `finish` handler checks: workspace unchanged, or `session.verified == true` for the current tree hash.
- An edit after a pass clears the verified flag.
- If agent calls `finish` before a pass, the harness runs verify; `finish` succeeds only if it passes, or for [failures that the change did not cause](#failures-that-the-change-did-not-cause).
- In an interactive session, a plain closing message on a changed workspace runs verify too. If verify fails and the model then replies without changing anything, the goal ends as `failed` with `verify_failed`, because running the same check again would not help.

## Influences

- zeroshot (independent validators), SWE-agent (test-driven loops), Aider (test output in the repair turn), opencode-harness `finish` event, MartinLoop (verifier passes as budgeted steps).

## Related

- [session-director.md](./session-director.md) — `verifying` state, caps  
- [model-router.md](./model-router.md) — escalation on repeated fail  
- [tool-runtime.md](./tool-runtime.md) — patch before verify  
- [tools/test.md](./tools/test.md) — targeted test runs
