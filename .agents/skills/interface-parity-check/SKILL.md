---
name: interface-parity-check
description: Use to check that the muxon CLI and the muxon desktop app behave the same. Use before designing a feature or fix that a user can see, when reviewing a diff or PR that touches internal/app, internal/director, internal/ui, cmd/muxon or harness/desktop, and to audit both interfaces for drift. Also use when something works in one interface and not in the other ("the desktop app doesn't see my key"), even if nobody mentions parity.
---

# Interface parity check

The rule is `.agents/rules/interface-parity.mdc`. Read it first. This skill is how to apply it. What may differ today is in [Differences from the CLI](../../../docs/harness-architecture/desktop-plan.md#differences-from-the-cli).

## When designing

1. Say what the user gets in one line, without naming a key, flag, button or screen. That part belongs in `internal/app` or below.
2. Write the function, event or setting in `internal/app` that gives it, and its test without an interface.
3. Write one line for each interface: how the user reaches it, and what they see when it fails.
4. If one interface won't have it, say why, and add the row to the table.

## When reviewing

```bash
git diff --stat origin/main... -- harness/internal harness/cmd harness/desktop
```

| The diff changes | Check |
|------------------|-------|
| `internal/app`: a function, event or option | Both interfaces use it, or the table has a row |
| `director.Config` or its defaults | The value in `app.Session`, `muxon run` and evals |
| Only `internal/ui` or `cmd/muxon` | Is it behavior? Then the desktop app needs it too |
| Only `harness/desktop` | Is it behavior? Then the CLI needs it too |
| Files under `~/.muxon`, or the database | The other interface still reads them, also in the version before |

In interface code, look for decisions: reading settings, choosing a provider, comparing a state or reason, computing cost, reading a tool's arguments. Each one is a second copy, or will be. It belongs in `internal/app`.

## When auditing both interfaces

Change nothing. The result is a ranked list of findings.

1. List what may differ:

```bash
.agents/skills/interface-parity-check/scripts/compare-interfaces.sh
```

2. The script matches names, so each line is only a question. A name can be missing because the interface reaches the same thing another way: the desktop app calls `app.Open`, and the CLI does the same steps by hand. A common name such as `Close` can also match something else, so a gap can be hidden. Read the code on both sides.
3. The script can't see order, timing or defaults. Follow each of these through both interfaces, from the user's action to `internal/app`:
   - start in a folder: settings, `.env`, key, provider, model, trust
   - send a goal, stop it, and close the interface while it runs
   - every answer to a command approval and to a question
   - a goal that is verified, not verified, failed, paused and cancelled
   - undo, resume, and a change of model during a goal
   - each failure: no key, a refused key, a broken settings file, no network
4. **Prove it.** Run the same steps on both sides in a throwaway test: the scripted provider (`internal/provider/scripted`) with `tui.NewModel` and with `state.NewChat`. Delete the test afterwards. A finding without steps that show it is a suspicion, and the report must say so.
5. Leave out what the table lists, but check that each row is still true.
6. Rank by harm: does something the user did not allow, gives a different result, can't be done in one interface, says it differently. For each, give `file:line` on both sides, the steps that show it, and what should move to `internal/app`. End with what you checked and found the same.

## Fixing a difference

Move the better version to `internal/app` with its test, make both interfaces call it, and delete both copies. Don't port code from one interface to the other. Then run the tests of both modules:

```bash
(cd harness && go test ./...) && (cd harness/desktop && go test ./...)
```

## Example

- **Reported:** a key in the project's `.env` works in the CLI, but the desktop app says that no provider has a key.
- **Wrong:** call `config.LoadDotEnv` when the desktop app starts, as `cmd/muxon` does. It changes the whole process, so the next project that the user opens gets the keys of the first.
- **Right:** `internal/app` reads `.env` for each session, and both interfaces get it without code of their own.
